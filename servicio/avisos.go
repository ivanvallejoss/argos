package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Avisos por WhatsApp. Gatus le avisa a argos cada caída y cada recuperación
// (su proveedor "custom" de alertas), y argos decide qué le pide a bottero:
//
//   - Con internet en casa, el aviso sale tal cual.
//   - Durante un corte de internet, una caída se retiene: desde acá no se
//     puede saber si el sistema está caído. Si se recupera, se descarta en
//     silencio. Si cuando vuelve internet una medición nueva lo sigue dando
//     por caído, sale recién ahí.
//   - Al volver internet sale un solo mensaje con el horario del corte.
//   - Si bottero no responde, argos guarda el mensaje y reintenta.
//
// Todo vive en memoria: un reinicio de argos pierde lo retenido y lo que
// esperaba a bottero.

const (
	// Valores de [ALERT_TRIGGERED_OR_RESOLVED] en Gatus.
	avisoCaido      = "TRIGGERED"
	avisoRecuperado = "RESOLVED"

	maxCuerpoAviso = 4 << 10

	// Un corte más corto que esto no se avisa: es lo que tarda un sistema en
	// pasar a "caído".
	corteMinimo = 3 * time.Minute
	// Tope de mensajes por hora hacia bottero. Frena un bucle (un sistema que
	// oscila, un error de argos) antes de que el número mande una ráfaga.
	topePorHora = 20
	// Un mensaje que esperó más que esto a bottero sale con la hora del aviso.
	demoraConHora = 15 * time.Minute
	// Mensajes que pueden esperar a bottero; pasado esto se pierde el más viejo.
	maxCola = 50
	// Cada cuánto se reintenta un envío que bottero no tomó.
	cadaReintento = 15 * time.Second
)

// pedidoAviso es el cuerpo que manda Gatus (ver gatus/config.yaml).
type pedidoAviso struct {
	Estado      string `json:"estado"`
	Nombre      string `json:"nombre"`
	Descripcion string `json:"descripcion"`
}

type saliente struct {
	texto  string
	creado time.Time
}

type avisos struct {
	destino string // dirección del conector de bottero, con el destino incluido
	http    *http.Client
	log     *slog.Logger

	mu sync.Mutex
	// retenidos: caídas que llegaron durante un corte de internet, por nombre
	// del sistema, con su descripción.
	retenidos map[string]string
	// corteDesde: cuándo argos vio cortarse internet; cero si no hay corte.
	corteDesde time.Time
	// internetVolvio: cuándo argos vio volver internet por última vez.
	internetVolvio time.Time
	cola           []saliente
	// encolados: momento de cada mensaje de la última hora, para el tope.
	encolados []time.Time
	frenado   bool

	despertar chan struct{}
}

func nuevosAvisos(destino string, log *slog.Logger) *avisos {
	return &avisos{
		destino:   destino,
		http:      &http.Client{Timeout: 5 * time.Second},
		log:       log,
		retenidos: map[string]string{},
		despertar: make(chan struct{}, 1),
	}
}

// recibir toma un aviso de Gatus. internet es el estado de internet en casa
// según la última lectura.
func (av *avisos) recibir(p pedidoAviso, internet Estado, ahora time.Time) {
	av.mu.Lock()
	defer av.mu.Unlock()
	switch p.Estado {
	case avisoCaido:
		if internet == EstadoCaido {
			av.retenidos[p.Nombre] = p.Descripcion
			if av.corteDesde.IsZero() {
				av.corteDesde = ahora
			}
			av.log.Info("aviso retenido: no hay internet en casa", "sistema", p.Nombre)
			return
		}
		av.encolar(textoCaido(p.Nombre, p.Descripcion, false), ahora)
	case avisoRecuperado:
		if _, estaba := av.retenidos[p.Nombre]; estaba {
			delete(av.retenidos, p.Nombre)
			av.log.Info("aviso retenido descartado: el sistema se recuperó", "sistema", p.Nombre)
			return
		}
		av.encolar("🟢 RECUPERADO · "+p.Nombre, ahora)
	}
}

// revisar mira la lectura más nueva: detecta el corte y la vuelta de
// internet, y suelta las caídas retenidas que siguen en pie.
func (av *avisos) revisar(r Respuesta, ahora time.Time) {
	av.mu.Lock()
	defer av.mu.Unlock()
	switch r.Internet {
	case EstadoCaido:
		if av.corteDesde.IsZero() {
			av.corteDesde = ahora
			av.log.Info("se cortó internet en casa")
		}
	case EstadoOK:
		if !av.corteDesde.IsZero() {
			if ahora.Sub(av.corteDesde) >= corteMinimo {
				av.encolar(textoCorte(av.corteDesde, ahora), ahora)
			}
			av.log.Info("volvió internet en casa", "duracion", ahora.Sub(av.corteDesde).Round(time.Second))
			av.corteDesde = time.Time{}
			av.internetVolvio = ahora
		}
		for _, t := range r.Sistemas {
			desc, retenido := av.retenidos[t.Nombre]
			if !retenido || t.Estado != EstadoCaido || t.HaceS < 0 {
				continue
			}
			// Solo cuenta una medición hecha con internet de vuelta.
			medido := ahora.Add(-time.Duration(t.HaceS) * time.Second)
			if !medido.After(av.internetVolvio) {
				continue
			}
			delete(av.retenidos, t.Nombre)
			av.encolar(textoCaido(t.Nombre, desc, true), ahora)
		}
	}
}

// encolar deja un mensaje para bottero, salvo que se haya pasado el tope.
// Se llama con av.mu tomado.
func (av *avisos) encolar(texto string, ahora time.Time) {
	desde := ahora.Add(-time.Hour)
	i := 0
	for i < len(av.encolados) && !av.encolados[i].After(desde) {
		i++
	}
	av.encolados = av.encolados[i:]

	if len(av.encolados) >= topePorHora {
		av.log.Warn("aviso descartado por el tope", "tope_por_hora", topePorHora, "texto", texto)
		if av.frenado {
			return
		}
		av.frenado = true
		texto = fmt.Sprintf("⚠️ Argos frenó los avisos: van más de %d en una hora. Los siguientes no salen hasta que baje el ritmo.", topePorHora)
	} else {
		av.frenado = false
		av.encolados = append(av.encolados, ahora)
	}

	if len(av.cola) >= maxCola {
		av.log.Warn("cola de avisos llena: se pierde el más viejo", "texto", av.cola[0].texto)
		av.cola = av.cola[1:]
	}
	av.cola = append(av.cola, saliente{texto: texto, creado: ahora})
	select {
	case av.despertar <- struct{}{}:
	default:
	}
}

// correr manda a bottero lo que haya en la cola, en orden, y reintenta cada
// tanto lo que no pudo salir.
func (av *avisos) correr(ctx context.Context, reloj func() time.Time) {
	t := time.NewTicker(cadaReintento)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-av.despertar:
		case <-t.C:
		}
		av.despachar(ctx, reloj)
	}
}

// despachar manda de a uno desde el frente de la cola y para en el primero
// que bottero no toma.
func (av *avisos) despachar(ctx context.Context, reloj func() time.Time) {
	for ctx.Err() == nil {
		av.mu.Lock()
		if len(av.cola) == 0 {
			av.mu.Unlock()
			return
		}
		s := av.cola[0]
		av.mu.Unlock()

		texto := s.texto
		if reloj().Sub(s.creado) >= demoraConHora {
			texto = "Aviso de las " + s.creado.Format("15:04") + "\n\n" + texto
		}
		reintentar, err := av.enviar(ctx, texto)
		if err != nil {
			av.log.Warn("bottero no tomó el aviso", "error", err, "se_reintenta", reintentar)
			if reintentar {
				return
			}
		}
		// Sale del frente: lo tomó bottero, o el pedido es inválido y
		// repetirlo no lo arregla.
		av.mu.Lock()
		if len(av.cola) > 0 && av.cola[0] == s {
			av.cola = av.cola[1:]
		}
		av.mu.Unlock()
	}
}

// enviar le pide un envío a bottero. reintentar dice si tiene sentido volver
// a pedirlo: sí cuando bottero no responde o falló su base; no cuando rechaza
// el pedido (destino desconocido, texto inválido).
func (av *avisos) enviar(ctx context.Context, texto string) (reintentar bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, av.destino, strings.NewReader(texto))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	resp, err := av.http.Do(req)
	if err != nil {
		return true, err
	}
	defer resp.Body.Close()
	cuerpo, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	switch {
	case resp.StatusCode < 300:
		return false, nil
	case resp.StatusCode >= 500:
		return true, fmt.Errorf("bottero respondió %d: %s", resp.StatusCode, strings.TrimSpace(string(cuerpo)))
	}
	return false, fmt.Errorf("bottero rechazó el pedido (%d): %s", resp.StatusCode, strings.TrimSpace(string(cuerpo)))
}

func textoCaido(nombre, descripcion string, trasCorte bool) string {
	t := "🔴 CAÍDO · " + nombre
	if descripcion != "" {
		t += "\n" + descripcion
	}
	if trasCorte {
		t += "\nSigue caído después del corte de internet en casa."
	}
	return t
}

func textoCorte(desde, hasta time.Time) string {
	if desde.Format("02/01") == hasta.Format("02/01") {
		return "🌐 Se cortó internet en casa de " + desde.Format("15:04") + " a " + hasta.Format("15:04") +
			". En ese rato no se midió ningún sistema."
	}
	return "🌐 Se cortó internet en casa del " + desde.Format("02/01 15:04") + " al " + hasta.Format("02/01 15:04") +
		". En ese rato no se midió ningún sistema."
}

// nuevoServidorAvisos es la entrada de los avisos de Gatus. Va en una
// dirección aparte de la del panel, que `tailscale serve` no publica: la
// tablet no llega acá.
func nuevoServidorAvisos(a *app) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /aviso", func(w http.ResponseWriter, r *http.Request) {
		var p pedidoAviso
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCuerpoAviso))
		if err := dec.Decode(&p); err != nil {
			a.log.Warn("aviso inválido", "error", err)
			http.Error(w, "cuerpo inválido", http.StatusBadRequest)
			return
		}
		p.Nombre = strings.TrimSpace(p.Nombre)
		p.Descripcion = strings.TrimSpace(p.Descripcion)
		if p.Nombre == "" || (p.Estado != avisoCaido && p.Estado != avisoRecuperado) {
			a.log.Warn("aviso inválido", "estado", p.Estado, "sistema", p.Nombre)
			http.Error(w, "falta el nombre o el estado no es TRIGGERED ni RESOLVED", http.StatusBadRequest)
			return
		}
		a.log.Info("aviso de Gatus", "estado", p.Estado, "sistema", p.Nombre)
		a.avisos.recibir(p, a.respuesta().Internet, a.reloj())
		w.WriteHeader(http.StatusAccepted)
	})
	return mux
}

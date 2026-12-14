package main

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Grupos de Gatus que entiende el panel.
const (
	grupoSistemas = "sistemas"
	grupoControl  = "control"
)

type Estado string

const (
	EstadoOK          Estado = "ok"
	EstadoFallando    Estado = "fallando"     // falló la última medición, todavía no alcanza para darlo por caído
	EstadoCaido       Estado = "caido"        // varias fallas seguidas
	EstadoSinDato     Estado = "sin_dato"     // no hay medición reciente o no se puede medir
	EstadoSinInternet Estado = "sin_internet" // solo para el estado general
	EstadoNoMide      Estado = "no_mide"      // solo para el estado general: Gatus no responde o no mide
)

// reglas de lectura de las mediciones.
type reglas struct {
	FallasParaCaido int           // fallas seguidas para pasar de "fallando" a "caído"
	Vigencia        time.Duration // una medición más vieja que esto ya no cuenta
	Historial       int           // cuántas mediciones muestra cada fila
}

var reglasPorDefecto = reglas{
	FallasParaCaido: 3,               // con chequeos cada 60 s: unos 3 minutos
	Vigencia:        3 * time.Minute, // tres intervalos de Gatus
	Historial:       30,              // una barra por chequeo: la última media hora (Gatus guarda 100)
}

// lectura es lo último que el servicio sabe de Gatus.
type lectura struct {
	endpoints   []gatusEndpoint
	gatusFallo  bool // el último pedido a Gatus no funcionó
	leidaAlguna bool // hubo al menos una lectura buena desde que arrancó

	// Disponibilidad de 30 días por clave de Gatus (0 a 1). Se lee aparte, cada
	// 5 minutos, y se suma al armar la respuesta.
	disponibilidad map[string]float64
}

// Respuesta es el contrato con la página: estados ya resueltos, sin datos
// crudos de Gatus.
type Respuesta struct {
	Version  string    `json:"version"`
	General  General   `json:"general"`
	Internet Estado    `json:"internet"`
	Sistemas []Tarjeta `json:"sistemas"`
}

// General es el resumen del encabezado, ya redactado: tramos de texto con su
// tono, que la página pinta separados por " · ".
type General struct {
	Estado Estado  `json:"estado"`
	Partes []Parte `json:"partes"`
}

type Parte struct {
	Texto string `json:"texto"`
	Tono  Tono   `json:"tono,omitempty"`
}

// Tono dice de qué color pinta la página un tramo del resumen.
type Tono string

const (
	TonoNormal     Tono = ""
	TonoCaido      Tono = "caido"
	TonoFallando   Tono = "fallando"
	TonoTenue      Tono = "tenue"      // sin datos
	TonoSecundario Tono = "secundario" // lo que acompaña: "5 de 5", un motivo
)

// Tarjeta es una fila del panel.
type Tarjeta struct {
	Nombre string `json:"nombre"`
	Estado Estado `json:"estado"`
	// La última medición ("HTTP 200 · 84 ms") o, sin dato, el motivo corto que
	// la página muestra junto al estado ("medición vieja").
	Detalle string `json:"detalle"`
	HaceS   int    `json:"hace_s"` // segundos desde la última medición; -1 si no hay
	// Tiempo de respuesta de la última medición, solo si funcionó; -1 si no.
	LatenciaMs int `json:"latencia_ms"`
	// Segundos desde la primera falla de la racha actual (con fallas o caído); -1
	// en los demás estados. Si fallaron todas las mediciones leídas (una más que
	// el historial), la racha empezó antes: DesdeMas avisa que es un mínimo.
	DesdeS    int    `json:"desde_s"`
	DesdeMas  bool   `json:"desde_mas,omitempty"`
	Historial []bool `json:"historial"` // de la más vieja a la más nueva
	// Porcentaje de chequeos exitosos en 30 días, truncado a dos decimales para
	// que 99,996% no se muestre como 100%. Ausente si Gatus no lo dio.
	Disponibilidad30d *float64 `json:"disponibilidad_30d,omitempty"`
}

const nombreNotebook = "Notebook"

// calcular arma la respuesta para la página a partir de la última lectura.
func calcular(l lectura, ahora time.Time, r reglas) Respuesta {
	var sistemas, controles, dominios []gatusEndpoint
	ultimaMedicion := time.Time{}
	for _, ep := range l.endpoints {
		ep.Resultados = ordenados(ep.Resultados)
		if n := len(ep.Resultados); n > 0 && ep.Resultados[n-1].Momento.After(ultimaMedicion) {
			ultimaMedicion = ep.Resultados[n-1].Momento
		}
		switch ep.Grupo {
		case grupoSistemas:
			sistemas = append(sistemas, ep)
		case grupoControl:
			controles = append(controles, ep)
		case grupoDominios:
			dominios = append(dominios, ep)
		}
	}

	// ¿Gatus está midiendo? Si no, nada de lo demás es confiable.
	mide := !ultimaMedicion.IsZero() && ahora.Sub(ultimaMedicion) <= r.Vigencia
	internet := EstadoSinDato
	if mide {
		internet = estadoInternet(controles, ahora, r)
	}

	// Orden alfabético por nombre, sin depender del orden en que responde Gatus.
	sort.SliceStable(sistemas, func(i, j int) bool {
		return strings.ToLower(sistemas[i].Nombre) < strings.ToLower(sistemas[j].Nombre)
	})
	tarjetas := make([]Tarjeta, 0, len(sistemas)+1)
	for _, ep := range sistemas {
		t := tarjetaSistema(ep, internet, ahora, r)
		if v, ok := l.disponibilidad[ep.Clave]; ok {
			t.Disponibilidad30d = porcentajeTruncado(v)
		}
		tarjetas = append(tarjetas, t)
	}
	tarjetas = append(tarjetas, tarjetaNotebook(l, mide, ultimaMedicion, ahora))

	return Respuesta{
		General:  estadoGeneral(l, mide, internet, tarjetas, avisosDeDominios(dominios, ahora)),
		Internet: internet,
		Sistemas: tarjetas,
	}
}

// ordenados devuelve una copia de los resultados de la más vieja a la más
// nueva. Gatus ya los manda así, pero el panel no depende de eso.
func ordenados(rs []gatusResultado) []gatusResultado {
	c := append([]gatusResultado(nil), rs...)
	sort.SliceStable(c, func(i, j int) bool { return c[i].Momento.Before(c[j].Momento) })
	return c
}

// estadoInternet: hay internet si al menos un control reciente funcionó; se
// cortó si todos los controles recientes fallaron.
func estadoInternet(controles []gatusEndpoint, ahora time.Time, r reglas) Estado {
	recientes, fallidos := 0, 0
	for _, c := range controles {
		n := len(c.Resultados)
		if n == 0 {
			continue
		}
		ult := c.Resultados[n-1]
		if ahora.Sub(ult.Momento) > r.Vigencia {
			continue
		}
		recientes++
		if ult.Exito {
			return EstadoOK
		}
		fallidos++
	}
	if recientes > 0 && fallidos == recientes {
		return EstadoCaido
	}
	return EstadoSinDato
}

func tarjetaSistema(ep gatusEndpoint, internet Estado, ahora time.Time, r reglas) Tarjeta {
	t := Tarjeta{Nombre: ep.Nombre, HaceS: -1, LatenciaMs: -1, DesdeS: -1, Historial: historial(ep.Resultados, r.Historial)}
	n := len(ep.Resultados)
	if n == 0 {
		t.Estado, t.Detalle = EstadoSinDato, "todavía sin medir"
		return t
	}
	ult := ep.Resultados[n-1]
	t.HaceS = max(0, int(ahora.Sub(ult.Momento).Seconds()))
	switch {
	case ahora.Sub(ult.Momento) > r.Vigencia:
		t.Estado, t.Detalle = EstadoSinDato, "medición vieja"
	case internet == EstadoCaido:
		t.Estado, t.Detalle = EstadoSinDato, "sin internet"
	case ult.Exito:
		t.Estado, t.Detalle = EstadoOK, detalleMedicion(ult)
		t.LatenciaMs = int(time.Duration(ult.Duracion).Milliseconds())
	default:
		t.Estado, t.Detalle = EstadoFallando, detalleMedicion(ult)
		seguidas := fallasSeguidas(ep.Resultados)
		if seguidas >= r.FallasParaCaido {
			t.Estado = EstadoCaido
		}
		primera := ep.Resultados[n-seguidas]
		t.DesdeS = max(0, int(ahora.Sub(primera.Momento).Seconds()))
		t.DesdeMas = seguidas == n && n > r.Historial
	}
	return t
}

// tarjetaNotebook no sale de un chequeo de Gatus (sería monitorearse a sí
// misma): la arma argos según si Gatus tiene mediciones recientes. "Hace"
// muestra la edad de la última medición de Gatus, de cualquier chequeo.
func tarjetaNotebook(l lectura, mide bool, ultimaMedicion, ahora time.Time) Tarjeta {
	t := Tarjeta{Nombre: nombreNotebook, Estado: EstadoOK, Detalle: "Gatus al día", HaceS: -1, LatenciaMs: -1, DesdeS: -1, Historial: []bool{}}
	if !ultimaMedicion.IsZero() {
		t.HaceS = max(0, int(ahora.Sub(ultimaMedicion).Seconds()))
	}
	if !mide {
		// La notebook responde (es la que arma esta respuesta), pero no mide.
		t.Estado = EstadoFallando
		t.Detalle = motivoNoMide(l)
	}
	return t
}

func motivoNoMide(l lectura) string {
	if l.gatusFallo || !l.leidaAlguna {
		return "Gatus no responde"
	}
	return "Gatus no está midiendo"
}

// estadoGeneral redacta el resumen del encabezado. Orden: la notebook no mide,
// corte de internet, sistemas caídos y con fallas (o, si no hay, dominios por
// vencer), y al final los sistemas sin datos.
func estadoGeneral(l lectura, mide bool, internet Estado, tarjetas []Tarjeta, dominios []avisoDominio) General {
	if !mide {
		return General{EstadoNoMide, []Parte{{"La notebook no mide", TonoFallando}, {motivoNoMide(l), TonoSecundario}}}
	}
	if internet == EstadoCaido {
		return General{EstadoSinInternet, []Parte{{"Se cortó internet en casa", TonoNormal}, {"no se puede medir", TonoSecundario}}}
	}
	var caidos, fallando, sinDato []string
	sistemas := 0
	for _, t := range tarjetas {
		if t.Nombre == nombreNotebook {
			continue
		}
		sistemas++
		switch t.Estado {
		case EstadoCaido:
			caidos = append(caidos, t.Nombre)
		case EstadoFallando:
			fallando = append(fallando, t.Nombre)
		case EstadoSinDato:
			sinDato = append(sinDato, t.Nombre)
		}
	}

	estado := EstadoOK
	var partes []Parte
	switch {
	case len(caidos) > 0 || len(fallando) > 0:
		if len(caidos) > 0 {
			estado = EstadoCaido
			partes = append(partes, Parte{resumir(caidos, "caído", "caídos"), TonoCaido})
		} else {
			estado = EstadoFallando
		}
		if len(fallando) > 0 {
			partes = append(partes, Parte{resumir(fallando, "con fallas", "con fallas"), TonoFallando})
		}
	case len(dominios) > 0:
		// Debajo de los sistemas: un dominio por vencer da días de margen.
		estado = EstadoFallando
		partes = partesDominios(dominios)
	}
	if len(sinDato) > 0 {
		if len(partes) == 0 && len(sinDato) == sistemas {
			return General{EstadoSinDato, []Parte{{"Esperando mediciones", TonoTenue}}}
		}
		if estado == EstadoOK {
			estado = EstadoSinDato
		}
		partes = append(partes, Parte{resumir(sinDato, "sin datos", "sistemas sin datos"), TonoTenue})
	}
	if len(partes) == 0 {
		total := strconv.Itoa(len(tarjetas))
		return General{EstadoOK, []Parte{{"Todo arriba", TonoNormal}, {total + " de " + total, TonoSecundario}}}
	}
	return General{estado, partes}
}

// resumir nombra al sistema si es uno solo, y si no, los cuenta:
// "bottero caído", "2 caídos".
func resumir(nombres []string, uno, varios string) string {
	if len(nombres) == 1 {
		return nombres[0] + " " + uno
	}
	return strconv.Itoa(len(nombres)) + " " + varios
}

// detalleMedicion describe la última medición sin exponer errores ni
// direcciones: código HTTP y tiempo, o "sin respuesta".
func detalleMedicion(r gatusResultado) string {
	ms := time.Duration(r.Duracion).Milliseconds()
	switch {
	case r.HTTPStatus > 0:
		return fmt.Sprintf("HTTP %d · %d ms", r.HTTPStatus, ms)
	case r.Exito:
		return fmt.Sprintf("%d ms", ms)
	}
	return "Sin respuesta"
}

func fallasSeguidas(rs []gatusResultado) int {
	n := 0
	for i := len(rs) - 1; i >= 0 && !rs[i].Exito; i-- {
		n++
	}
	return n
}

func historial(rs []gatusResultado, max int) []bool {
	if len(rs) > max {
		rs = rs[len(rs)-max:]
	}
	h := make([]bool, len(rs))
	for i, r := range rs {
		h[i] = r.Exito
	}
	return h
}

// porcentajeTruncado pasa una fracción (0 a 1) a porcentaje con dos decimales,
// siempre hacia abajo.
func porcentajeTruncado(fraccion float64) *float64 {
	v := math.Floor(fraccion*10000+1e-9) / 100
	return &v
}

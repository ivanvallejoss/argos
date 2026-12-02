package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func avisosDePrueba() *avisos {
	return nuevosAvisos("http://127.0.0.1:1/send/alertas", slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func textos(av *avisos) []string {
	av.mu.Lock()
	defer av.mu.Unlock()
	out := make([]string, len(av.cola))
	for i, s := range av.cola {
		out[i] = s.texto
	}
	return out
}

// respuestaCon arma lo que ve revisar: el estado de internet y una tarjeta.
func respuestaCon(internet Estado, nombre string, estado Estado, haceS int) Respuesta {
	return Respuesta{Internet: internet, Sistemas: []Tarjeta{{Nombre: nombre, Estado: estado, HaceS: haceS}}}
}

func TestConInternetElAvisoSaleTalCual(t *testing.T) {
	av := avisosDePrueba()
	av.recibir(pedidoAviso{avisoCaido, "Bricka", "No responde"}, EstadoOK, ahoraPrueba)
	av.recibir(pedidoAviso{avisoRecuperado, "Bricka", "No responde"}, EstadoOK, ahoraPrueba.Add(5*time.Minute))
	got := textos(av)
	if len(got) != 2 || got[0] != "🔴 CAÍDO · Bricka\nNo responde" || got[1] != "🟢 RECUPERADO · Bricka" {
		t.Fatalf("cola = %q", got)
	}
}

func TestCorteDeInternetRetieneYDescartaLoQueSeRecupera(t *testing.T) {
	av := avisosDePrueba()
	t0 := ahoraPrueba
	av.revisar(respuestaCon(EstadoCaido, "Bricka", EstadoSinDato, 10), t0)
	av.recibir(pedidoAviso{avisoCaido, "Bricka", "No responde"}, EstadoCaido, t0.Add(3*time.Minute))
	if got := textos(av); len(got) != 0 {
		t.Fatalf("durante el corte no sale nada: %q", got)
	}
	// Vuelve internet a los 40 minutos: sale solo el mensaje del corte.
	vuelta := t0.Add(40 * time.Minute)
	av.revisar(respuestaCon(EstadoOK, "Bricka", EstadoOK, 5), vuelta)
	av.recibir(pedidoAviso{avisoRecuperado, "Bricka", "No responde"}, EstadoOK, vuelta.Add(2*time.Minute))
	got := textos(av)
	if len(got) != 1 || !strings.HasPrefix(got[0], "🌐 Se cortó internet en casa de 15:00 a 15:40") {
		t.Fatalf("cola = %q", got)
	}
}

func TestCaidaRetenidaSaleSiSigueCaidaConInternetDeVuelta(t *testing.T) {
	av := avisosDePrueba()
	t0 := ahoraPrueba
	av.revisar(respuestaCon(EstadoCaido, "Bricka", EstadoSinDato, 10), t0)
	av.recibir(pedidoAviso{avisoCaido, "Bricka", "No responde"}, EstadoCaido, t0.Add(3*time.Minute))

	// Internet vuelve, pero la última medición de Bricka es de antes: espera.
	vuelta := t0.Add(10 * time.Minute)
	av.revisar(respuestaCon(EstadoOK, "Bricka", EstadoCaido, 20), vuelta)
	if got := textos(av); len(got) != 1 {
		t.Fatalf("todavía solo el mensaje del corte: %q", got)
	}
	// Una medición nueva lo sigue dando por caído: sale.
	av.revisar(respuestaCon(EstadoOK, "Bricka", EstadoCaido, 5), vuelta.Add(30*time.Second))
	got := textos(av)
	if len(got) != 2 || got[1] != "🔴 CAÍDO · Bricka\nNo responde\nSigue caído después del corte de internet en casa." {
		t.Fatalf("cola = %q", got)
	}
	// Y la recuperación posterior también sale.
	av.recibir(pedidoAviso{avisoRecuperado, "Bricka", ""}, EstadoOK, vuelta.Add(10*time.Minute))
	if got := textos(av); len(got) != 3 || got[2] != "🟢 RECUPERADO · Bricka" {
		t.Fatalf("cola = %q", got)
	}
}

func TestCorteCortoNoSeAvisa(t *testing.T) {
	av := avisosDePrueba()
	av.revisar(respuestaCon(EstadoCaido, "Bricka", EstadoSinDato, 10), ahoraPrueba)
	av.revisar(respuestaCon(EstadoOK, "Bricka", EstadoOK, 5), ahoraPrueba.Add(time.Minute))
	if got := textos(av); len(got) != 0 {
		t.Fatalf("cola = %q", got)
	}
}

func TestTopePorHora(t *testing.T) {
	av := avisosDePrueba()
	for i := 0; i < topePorHora+5; i++ {
		av.recibir(pedidoAviso{avisoCaido, "Bricka", ""}, EstadoOK, ahoraPrueba.Add(time.Duration(i)*time.Second))
	}
	got := textos(av)
	if len(got) != topePorHora+1 || !strings.HasPrefix(got[topePorHora], "⚠️ Argos frenó los avisos") {
		t.Fatalf("cola de %d, último = %q", len(got), got[len(got)-1])
	}
	// Una hora después vuelve a dejar pasar.
	av.recibir(pedidoAviso{avisoRecuperado, "Bricka", ""}, EstadoOK, ahoraPrueba.Add(2*time.Hour))
	if got := textos(av); got[len(got)-1] != "🟢 RECUPERADO · Bricka" {
		t.Fatalf("último = %q", got[len(got)-1])
	}
}

// bottero de prueba: falla las primeras `fallas` veces y después guarda.
func botteroDePrueba(t *testing.T, fallas int, codigoFalla int) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var recibidos []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if fallas > 0 {
			fallas--
			http.Error(w, "falla", codigoFalla)
			return
		}
		cuerpo, _ := io.ReadAll(r.Body)
		recibidos = append(recibidos, r.Method+" "+r.URL.Path+" "+string(cuerpo))
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(s.Close)
	return s, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), recibidos...)
	}
}

func TestDespachaEnOrdenYReintentaSiBotteroFalla(t *testing.T) {
	bottero, recibidos := botteroDePrueba(t, 1, http.StatusServiceUnavailable)
	av := avisosDePrueba()
	av.destino = bottero.URL + "/send/alertas"
	av.recibir(pedidoAviso{avisoCaido, "Bricka", ""}, EstadoOK, ahoraPrueba)
	av.recibir(pedidoAviso{avisoRecuperado, "Bricka", ""}, EstadoOK, ahoraPrueba)
	reloj := func() time.Time { return ahoraPrueba }

	av.despachar(context.Background(), reloj) // bottero falla: queda todo
	if len(recibidos()) != 0 || len(textos(av)) != 2 {
		t.Fatalf("recibidos = %q, cola = %q", recibidos(), textos(av))
	}
	av.despachar(context.Background(), reloj)
	got := recibidos()
	if len(got) != 2 || got[0] != "POST /send/alertas 🔴 CAÍDO · Bricka" || got[1] != "POST /send/alertas 🟢 RECUPERADO · Bricka" {
		t.Fatalf("recibidos = %q", got)
	}
	if len(textos(av)) != 0 {
		t.Fatalf("cola = %q", textos(av))
	}
}

func TestPedidoRechazadoNoSeReintentaYElTardioLlevaLaHora(t *testing.T) {
	bottero, recibidos := botteroDePrueba(t, 1, http.StatusBadRequest)
	av := avisosDePrueba()
	av.destino = bottero.URL + "/send/alertas"
	av.recibir(pedidoAviso{avisoCaido, "VPS", ""}, EstadoOK, ahoraPrueba)
	av.recibir(pedidoAviso{avisoCaido, "Bricka", ""}, EstadoOK, ahoraPrueba)
	av.despachar(context.Background(), func() time.Time { return ahoraPrueba.Add(20 * time.Minute) })
	got := recibidos()
	if len(got) != 1 || got[0] != "POST /send/alertas Aviso de las 15:00\n\n🔴 CAÍDO · Bricka" {
		t.Fatalf("recibidos = %q", got)
	}
}

func TestEntradaDeAvisos(t *testing.T) {
	_, a := servidorDePrueba(t, "http://127.0.0.1:1")
	a.avisos = avisosDePrueba()
	s := httptest.NewServer(nuevoServidorAvisos(a))
	defer s.Close()

	pedir := func(cuerpo string) int {
		resp, err := http.Post(s.URL+"/aviso", "", strings.NewReader(cuerpo))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if c := pedir(`{"estado":"TRIGGERED","nombre":"Bricka","descripcion":"No responde"}`); c != http.StatusAccepted {
		t.Fatalf("código = %d", c)
	}
	if c := pedir(`{"estado":"OTRO","nombre":"Bricka"}`); c != http.StatusBadRequest {
		t.Fatalf("código = %d", c)
	}
	if c := pedir(`no es json`); c != http.StatusBadRequest {
		t.Fatalf("código = %d", c)
	}
	if got := textos(a.avisos); len(got) != 1 || got[0] != "🔴 CAÍDO · Bricka\nNo responde" {
		t.Fatalf("cola = %q", got)
	}
	// La página del panel no tiene esa entrada.
	panel, _ := servidorDePrueba(t, "http://127.0.0.1:1")
	resp, err := http.Post(panel.URL+"/aviso", "", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusAccepted {
		t.Fatal("el panel no tiene que aceptar avisos")
	}
}

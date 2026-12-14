package main

import (
	"strings"
	"testing"
	"time"
)

var ahoraPrueba = time.Date(2026, 11, 18, 15, 0, 0, 0, time.UTC)

// serie arma resultados cada 60 s que terminan `haceUltimo` antes de ahora.
// exitos se lee de más viejo a más nuevo.
func serie(haceUltimo time.Duration, exitos ...bool) []gatusResultado {
	rs := make([]gatusResultado, len(exitos))
	for i, ok := range exitos {
		edad := haceUltimo + time.Duration(len(exitos)-1-i)*time.Minute
		r := gatusResultado{Exito: ok, Momento: ahoraPrueba.Add(-edad), Duracion: int64(180 * time.Millisecond)}
		if ok {
			r.HTTPStatus = 200
		}
		rs[i] = r
	}
	return rs
}

func ep(grupo, nombre string, rs []gatusResultado) gatusEndpoint {
	return gatusEndpoint{Grupo: grupo, Nombre: nombre, Resultados: rs}
}

func controlesOK() []gatusEndpoint {
	return []gatusEndpoint{
		ep(grupoControl, "DNS de Google", serie(10*time.Second, true, true)),
		ep(grupoControl, "DNS de Quad9", serie(20*time.Second, true, true)),
	}
}

func leida(eps ...gatusEndpoint) lectura {
	return lectura{endpoints: eps, leidaAlguna: true}
}

func tarjeta(t *testing.T, r Respuesta, nombre string) Tarjeta {
	t.Helper()
	for _, c := range r.Sistemas {
		if c.Nombre == nombre {
			return c
		}
	}
	t.Fatalf("no hay tarjeta %q en %+v", nombre, r.Sistemas)
	return Tarjeta{}
}

// resumen junta los tramos del encabezado como los muestra la página.
func resumen(g General) string {
	textos := make([]string, len(g.Partes))
	for i, p := range g.Partes {
		textos[i] = p.Texto
	}
	return strings.Join(textos, " · ")
}

// tonos lista el tono de cada tramo, "-" para el normal.
func tonos(g General) string {
	ts := make([]string, len(g.Partes))
	for i, p := range g.Partes {
		ts[i] = string(p.Tono)
		if p.Tono == TonoNormal {
			ts[i] = "-"
		}
	}
	return strings.Join(ts, " ")
}

func TestTodoFunciona(t *testing.T) {
	eps := append(controlesOK(),
		ep(grupoSistemas, "VPS", serie(5*time.Second, true, true, true)),
		ep(grupoSistemas, "Bricka", serie(15*time.Second, true, true, true)),
		ep(grupoSistemas, "ivanvallejos.dev", serie(25*time.Second, true, true, true)),
	)
	r := calcular(leida(eps...), ahoraPrueba, reglasPorDefecto)

	// Cuenta también la notebook: 4 filas.
	if r.General.Estado != EstadoOK || resumen(r.General) != "Todo arriba · 4 de 4" || tonos(r.General) != "- secundario" {
		t.Fatalf("general = %+v", r.General)
	}
	if r.Internet != EstadoOK {
		t.Fatalf("internet = %s", r.Internet)
	}
	var nombres []string
	for _, c := range r.Sistemas {
		nombres = append(nombres, c.Nombre)
	}
	quiero := []string{"Bricka", "ivanvallejos.dev", "VPS", "Notebook"}
	if len(nombres) != len(quiero) {
		t.Fatalf("tarjetas = %v", nombres)
	}
	for i := range quiero {
		if nombres[i] != quiero[i] {
			t.Fatalf("orden = %v, quiero %v", nombres, quiero)
		}
	}
	b := tarjeta(t, r, "Bricka")
	if b.Detalle != "HTTP 200 · 180 ms" || b.HaceS != 15 || b.LatenciaMs != 180 || b.DesdeS != -1 || len(b.Historial) != 3 {
		t.Fatalf("bricka = %+v", b)
	}
	// La última medición de Gatus es la del VPS, hace 5 s.
	n := tarjeta(t, r, "Notebook")
	if n.Estado != EstadoOK || n.Detalle != "Gatus al día" || n.HaceS != 5 || n.LatenciaMs != -1 || n.DesdeS != -1 || len(n.Historial) != 0 {
		t.Fatalf("notebook = %+v", n)
	}
}

func TestUnaFallaEsFallandoYTresEsCaido(t *testing.T) {
	eps := append(controlesOK(),
		ep(grupoSistemas, "VPS", serie(5*time.Second, true, true, false)),
		ep(grupoSistemas, "Bricka", serie(5*time.Second, true, false, false, false)),
	)
	r := calcular(leida(eps...), ahoraPrueba, reglasPorDefecto)

	// La racha de fallas empieza en la primera falla, no en la última medición.
	if c := tarjeta(t, r, "VPS"); c.Estado != EstadoFallando || c.Detalle != "Sin respuesta" || c.DesdeS != 5 || c.LatenciaMs != -1 {
		t.Fatalf("vps = %+v", c)
	}
	if c := tarjeta(t, r, "Bricka"); c.Estado != EstadoCaido || c.DesdeS != 125 || c.DesdeMas {
		t.Fatalf("bricka = %+v", c)
	}
	if r.General.Estado != EstadoCaido || resumen(r.General) != "Bricka caído · VPS con fallas" || tonos(r.General) != "caido fallando" {
		t.Fatalf("general = %+v", r.General)
	}
}

func TestCaidaMasLargaQueElHistorial(t *testing.T) {
	// argos lee una medición más que el historial. Si fallaron todas, la caída
	// empezó antes y el valor es un mínimo: "hace más de 30 min".
	fallas := make([]bool, reglasPorDefecto.Historial+1)
	eps := append(controlesOK(), ep(grupoSistemas, "VPS", serie(5*time.Second, fallas...)))
	r := calcular(leida(eps...), ahoraPrueba, reglasPorDefecto)
	c := tarjeta(t, r, "VPS")
	if c.Estado != EstadoCaido || c.DesdeS != 5+30*60 || !c.DesdeMas || len(c.Historial) != reglasPorDefecto.Historial {
		t.Fatalf("vps = %+v", c)
	}

	// Si Gatus no tiene más mediciones que esas, la caída empezó con la primera.
	fallas = make([]bool, reglasPorDefecto.Historial)
	eps = append(controlesOK(), ep(grupoSistemas, "VPS", serie(5*time.Second, fallas...)))
	r = calcular(leida(eps...), ahoraPrueba, reglasPorDefecto)
	if c := tarjeta(t, r, "VPS"); c.DesdeS != 5+29*60 || c.DesdeMas {
		t.Fatalf("vps = %+v", c)
	}
}

func TestVariosCaidosSeCuentanYSinDatosVaAlFinal(t *testing.T) {
	eps := append(controlesOK(),
		ep(grupoSistemas, "VPS", serie(5*time.Second, false, false, false)),
		ep(grupoSistemas, "Bricka", serie(5*time.Second, false, false, false)),
		ep(grupoSistemas, "bottero", serie(4*time.Minute, true)),
	)
	r := calcular(leida(eps...), ahoraPrueba, reglasPorDefecto)
	if r.General.Estado != EstadoCaido || resumen(r.General) != "2 caídos · bottero sin datos" || tonos(r.General) != "caido tenue" {
		t.Fatalf("general = %+v", r.General)
	}
	if c := tarjeta(t, r, "bottero"); c.Estado != EstadoSinDato || c.Detalle != "medición vieja" || c.DesdeS != -1 {
		t.Fatalf("bottero = %+v", c)
	}
}

func TestSoloSinDatosNoEsAlerta(t *testing.T) {
	eps := append(controlesOK(),
		ep(grupoSistemas, "VPS", serie(5*time.Second, true)),
		ep(grupoSistemas, "bottero", nil),
	)
	r := calcular(leida(eps...), ahoraPrueba, reglasPorDefecto)
	if r.General.Estado != EstadoSinDato || resumen(r.General) != "bottero sin datos" {
		t.Fatalf("general = %+v", r.General)
	}
	if c := tarjeta(t, r, "bottero"); c.Detalle != "todavía sin medir" {
		t.Fatalf("bottero = %+v", c)
	}
}

func TestLentoMuestraCodigoYTiempo(t *testing.T) {
	lento := serie(5*time.Second, true, false)
	lento[1].HTTPStatus = 200
	lento[1].Duracion = int64(3500 * time.Millisecond)
	eps := append(controlesOK(), ep(grupoSistemas, "Bricka", lento))
	r := calcular(leida(eps...), ahoraPrueba, reglasPorDefecto)
	if c := tarjeta(t, r, "Bricka"); c.Estado != EstadoFallando || c.Detalle != "HTTP 200 · 3500 ms" || c.LatenciaMs != -1 {
		t.Fatalf("bricka = %+v", c)
	}
	if r.General.Estado != EstadoFallando || resumen(r.General) != "Bricka con fallas" {
		t.Fatalf("general = %+v", r.General)
	}
}

func TestSinInternetNoDaLosSistemasPorCaidos(t *testing.T) {
	eps := []gatusEndpoint{
		ep(grupoControl, "DNS de Google", serie(10*time.Second, true, false, false)),
		ep(grupoControl, "DNS de Quad9", serie(20*time.Second, true, false)),
		ep(grupoSistemas, "VPS", serie(5*time.Second, true, false, false, false)),
	}
	r := calcular(leida(eps...), ahoraPrueba, reglasPorDefecto)

	if r.Internet != EstadoCaido {
		t.Fatalf("internet = %s", r.Internet)
	}
	if r.General.Estado != EstadoSinInternet || resumen(r.General) != "Se cortó internet en casa · no se puede medir" {
		t.Fatalf("general = %+v", r.General)
	}
	if c := tarjeta(t, r, "VPS"); c.Estado != EstadoSinDato || c.Detalle != "sin internet" || c.DesdeS != -1 {
		t.Fatalf("vps = %+v", c)
	}
}

func TestUnControlCaidoNoEsCorteDeInternet(t *testing.T) {
	eps := []gatusEndpoint{
		ep(grupoControl, "DNS de Google", serie(10*time.Second, false, false)),
		ep(grupoControl, "DNS de Quad9", serie(20*time.Second, true, true)),
		ep(grupoSistemas, "VPS", serie(5*time.Second, true)),
	}
	r := calcular(leida(eps...), ahoraPrueba, reglasPorDefecto)
	if r.Internet != EstadoOK || r.General.Estado != EstadoOK {
		t.Fatalf("internet = %s, general = %+v", r.Internet, r.General)
	}
}

func TestMedicionesViejasEsNoMide(t *testing.T) {
	eps := append(
		[]gatusEndpoint{ep(grupoControl, "DNS de Google", serie(5*time.Minute, true))},
		ep(grupoSistemas, "VPS", serie(4*time.Minute, true)),
	)
	r := calcular(leida(eps...), ahoraPrueba, reglasPorDefecto)
	if r.General.Estado != EstadoNoMide || resumen(r.General) != "La notebook no mide · Gatus no está midiendo" {
		t.Fatalf("general = %+v", r.General)
	}
	if c := tarjeta(t, r, "VPS"); c.Estado != EstadoSinDato {
		t.Fatalf("vps = %+v", c)
	}
	// La última medición fue la del VPS, hace 4 minutos.
	if c := tarjeta(t, r, "Notebook"); c.Estado != EstadoFallando || c.Detalle != "Gatus no está midiendo" || c.HaceS != 240 {
		t.Fatalf("notebook = %+v", c)
	}
}

func TestGatusNuncaRespondio(t *testing.T) {
	r := calcular(lectura{gatusFallo: true}, ahoraPrueba, reglasPorDefecto)
	if r.General.Estado != EstadoNoMide || resumen(r.General) != "La notebook no mide · Gatus no responde" {
		t.Fatalf("general = %+v", r.General)
	}
	if len(r.Sistemas) != 1 || r.Sistemas[0].Nombre != "Notebook" || r.Sistemas[0].HaceS != -1 {
		t.Fatalf("tarjetas = %+v", r.Sistemas)
	}
}

func TestSinControlesEsperaMediciones(t *testing.T) {
	r := calcular(leida(ep(grupoSistemas, "VPS", nil)), ahoraPrueba, reglasPorDefecto)
	// Hay un sistema sin resultados y ninguna medición: Gatus no midió nada todavía.
	if r.General.Estado != EstadoNoMide {
		t.Fatalf("general = %+v", r.General)
	}
}

func TestResultadosDesordenadosUsaElMasNuevo(t *testing.T) {
	rs := serie(5*time.Second, false, false, true) // el último (más nuevo) es éxito
	rs[0], rs[2] = rs[2], rs[0]                    // Gatus los mandaría al revés
	eps := append(controlesOK(), ep(grupoSistemas, "VPS", rs))
	r := calcular(leida(eps...), ahoraPrueba, reglasPorDefecto)
	c := tarjeta(t, r, "VPS")
	if c.Estado != EstadoOK || c.HaceS != 5 {
		t.Fatalf("vps = %+v", c)
	}
	if c.Historial[0] || !c.Historial[2] {
		t.Fatalf("historial = %v", c.Historial)
	}
}

func TestHistorialRecortado(t *testing.T) {
	exitos := make([]bool, 40)
	for i := range exitos {
		exitos[i] = i%2 == 0
	}
	eps := append(controlesOK(), ep(grupoSistemas, "VPS", serie(5*time.Second, exitos...)))
	r := calcular(leida(eps...), ahoraPrueba, reglasPorDefecto)
	if h := tarjeta(t, r, "VPS").Historial; len(h) != reglasPorDefecto.Historial {
		t.Fatalf("historial de %d", len(h))
	}
}

func TestDisponibilidadEnLaTarjeta(t *testing.T) {
	eps := append(controlesOK(),
		gatusEndpoint{Grupo: grupoSistemas, Nombre: "Bricka", Clave: "sistemas_bricka", Resultados: serie(5*time.Second, true)},
		gatusEndpoint{Grupo: grupoSistemas, Nombre: "VPS", Clave: "sistemas_vps", Resultados: serie(5*time.Second, true)},
		gatusEndpoint{Grupo: grupoSistemas, Nombre: "ivanvallejos.dev", Clave: "sistemas_ivanvallejos-dev", Resultados: serie(5*time.Second, true)},
	)
	l := leida(eps...)
	// 99,996% no se redondea a 100: se trunca a 99,99.
	l.disponibilidad = map[string]float64{"sistemas_bricka": 0.998611, "sistemas_vps": 1, "sistemas_ivanvallejos-dev": 0.99996}
	r := calcular(l, ahoraPrueba, reglasPorDefecto)

	casos := map[string]float64{"Bricka": 99.86, "VPS": 100, "ivanvallejos.dev": 99.99}
	for nombre, quiero := range casos {
		c := tarjeta(t, r, nombre)
		if c.Disponibilidad30d == nil || *c.Disponibilidad30d != quiero {
			t.Errorf("%s: disponibilidad = %v, quiero %v", nombre, c.Disponibilidad30d, quiero)
		}
	}
	if n := tarjeta(t, r, "Notebook"); n.Disponibilidad30d != nil {
		t.Fatalf("la notebook no tiene disponibilidad: %+v", n)
	}
}

func TestSinDisponibilidadNoSeInventa(t *testing.T) {
	eps := append(controlesOK(), gatusEndpoint{Grupo: grupoSistemas, Nombre: "VPS", Clave: "sistemas_vps", Resultados: serie(5*time.Second, true)})
	r := calcular(leida(eps...), ahoraPrueba, reglasPorDefecto)
	if c := tarjeta(t, r, "VPS"); c.Disponibilidad30d != nil {
		t.Fatalf("vps = %+v", c)
	}
}

package main

import (
	"testing"
	"time"
)

// dominio arma el resultado de un chequeo diario de vencimiento.
func dominio(nombre string, hace time.Duration, exito bool, condicion string, errores ...string) gatusEndpoint {
	return gatusEndpoint{Grupo: grupoDominios, Nombre: nombre, Resultados: []gatusResultado{{
		Exito:       exito,
		Momento:     ahoraPrueba.Add(-hace),
		Errores:     errores,
		Condiciones: []gatusCondicion{{Condicion: condicion, Exito: exito}},
	}}}
}

func sistemasOK() []gatusEndpoint {
	return append(controlesOK(), ep(grupoSistemas, "Bricka", serie(5*time.Second, true)))
}

func TestDominioAlDiaNoAparece(t *testing.T) {
	eps := append(sistemasOK(), dominio("Bricka", 3*time.Hour, true, "[DOMAIN_EXPIRATION] > 360h"))
	r := calcular(leida(eps...), ahoraPrueba, reglasPorDefecto)
	if r.General.Estado != EstadoOK {
		t.Fatalf("general = %+v", r.General)
	}
	if len(r.Sistemas) != 2 { // Bricka y la Notebook: el dominio no suma tarjeta
		t.Fatalf("tarjetas = %+v", r.Sistemas)
	}
}

func TestDominioPorVencerVaAlCartel(t *testing.T) {
	eps := append(sistemasOK(), dominio("Bricka", 3*time.Hour, false, "[DOMAIN_EXPIRATION] (287h12m) > 360h"))
	r := calcular(leida(eps...), ahoraPrueba, reglasPorDefecto)
	quiero := General{EstadoFallando, "Con fallas: dominio de Bricka", "Vence en 11 días"}
	if r.General != quiero {
		t.Fatalf("general = %+v, quiero %+v", r.General, quiero)
	}
}

func TestVariosDominiosPorVencer(t *testing.T) {
	eps := append(sistemasOK(),
		dominio("Bricka", 3*time.Hour, false, "[DOMAIN_EXPIRATION] (30h) > 360h"),
		dominio("ivanvallejos.dev", 3*time.Hour, false, "[DOMAIN_EXPIRATION] (10h) > 360h"),
	)
	r := calcular(leida(eps...), ahoraPrueba, reglasPorDefecto)
	quiero := General{EstadoFallando, "Con fallas: dominios de Bricka, ivanvallejos.dev",
		"Bricka vence en 1 día · ivanvallejos.dev vence en menos de 1 día"}
	if r.General != quiero {
		t.Fatalf("general = %+v", r.General)
	}
}

func TestConsultaFallidaNoEsAviso(t *testing.T) {
	// Así queda un chequeo que corrió durante un corte de internet.
	eps := append(sistemasOK(), dominio("Bricka", 3*time.Hour, false, "[DOMAIN_EXPIRATION] (0s) > 360h",
		"error querying and parsing hostname using whois client: timeout"))
	r := calcular(leida(eps...), ahoraPrueba, reglasPorDefecto)
	if r.General.Estado != EstadoOK {
		t.Fatalf("general = %+v", r.General)
	}
}

func TestPorVencerAunqueElSitioNoResponda(t *testing.T) {
	eps := append(sistemasOK(), dominio("Bricka", 3*time.Hour, false, "[DOMAIN_EXPIRATION] (287h12m) > 360h",
		"Get \"https://ejemplo.com\": dial tcp: connection refused"))
	r := calcular(leida(eps...), ahoraPrueba, reglasPorDefecto)
	if r.General.Titulo != "Con fallas: dominio de Bricka" || r.General.Detalle != "Vence en 11 días" {
		t.Fatalf("general = %+v", r.General)
	}
}

func TestAvisoViejoNoCuenta(t *testing.T) {
	eps := append(sistemasOK(), dominio("Bricka", 50*time.Hour, false, "[DOMAIN_EXPIRATION] (287h12m) > 360h"))
	r := calcular(leida(eps...), ahoraPrueba, reglasPorDefecto)
	if r.General.Estado != EstadoOK {
		t.Fatalf("general = %+v", r.General)
	}
}

func TestSistemaCaidoTienePrioridadSobreDominio(t *testing.T) {
	eps := append(controlesOK(),
		ep(grupoSistemas, "Bricka", serie(5*time.Second, false, false, false)),
		dominio("ivanvallejos.dev", 3*time.Hour, false, "[DOMAIN_EXPIRATION] (287h12m) > 360h"),
	)
	r := calcular(leida(eps...), ahoraPrueba, reglasPorDefecto)
	if r.General.Estado != EstadoCaido || r.General.Titulo != "Caído: Bricka" {
		t.Fatalf("general = %+v", r.General)
	}
}

func TestTextosDeVencimiento(t *testing.T) {
	casos := []struct {
		condicion, quiero string
	}{
		{"[DOMAIN_EXPIRATION] (-48h) > 360h", "Venció"},
		{"[DOMAIN_EXPIRATION] (359h) > 360h", "Vence en 14 días"},
		{"[DOMAIN_EXPIRATION] > 360h", "Vence pronto"}, // sin el valor resuelto
		{"algo inesperado", "Vence pronto"},
	}
	for _, c := range casos {
		eps := append(sistemasOK(), dominio("Bricka", time.Hour, false, c.condicion))
		r := calcular(leida(eps...), ahoraPrueba, reglasPorDefecto)
		if r.General.Detalle != c.quiero {
			t.Errorf("%q → %q, quiero %q", c.condicion, r.General.Detalle, c.quiero)
		}
	}
}

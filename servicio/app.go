package main

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"
)

// app guarda la última lectura de Gatus y la renueva cada tanto.
type app struct {
	gatus   *clienteGatus
	reglas  reglas
	version string
	log     *slog.Logger
	reloj   func() time.Time
	// avisos decide qué se manda por WhatsApp; nil si los avisos están apagados.
	avisos *avisos

	ultima      atomic.Pointer[lectura]
	disponibles atomic.Pointer[map[string]float64]
}

func nuevaApp(g *clienteGatus, version string, log *slog.Logger) *app {
	a := &app{gatus: g, reglas: reglasPorDefecto, version: version, log: log, reloj: time.Now}
	a.ultima.Store(&lectura{})
	a.disponibles.Store(&map[string]float64{})
	return a
}

// respuesta calcula el estado en el momento del pedido, así las edades
// ("hace 40 s") salen del reloj de la notebook y no del de la tablet.
func (a *app) respuesta() Respuesta {
	l := *a.ultima.Load()
	l.disponibilidad = *a.disponibles.Load()
	r := calcular(l, a.reloj(), a.reglas)
	r.Version = a.version
	return r
}

// leer pide los estados a Gatus una vez. Si falla, conserva los datos
// anteriores: si la falla sigue, envejecen y el panel pasa a "no está midiendo".
func (a *app) leer(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	anterior := a.ultima.Load()
	// Una medición más que el historial: si fallaron todas, la caída empezó
	// antes de lo que muestra la fila.
	endpoints, err := a.gatus.estados(ctx, a.reglas.Historial+1)
	if err != nil {
		if !anterior.gatusFallo {
			a.log.Warn("no se pudo leer Gatus", "error", err)
		}
		siguiente := *anterior
		siguiente.gatusFallo = true
		a.ultima.Store(&siguiente)
		a.revisarAvisos()
		return
	}
	if anterior.gatusFallo {
		a.log.Info("Gatus responde de nuevo")
	}
	a.ultima.Store(&lectura{endpoints: endpoints, leidaAlguna: true})
	a.revisarAvisos()
}

func (a *app) revisarAvisos() {
	if a.avisos != nil {
		a.avisos.revisar(a.respuesta(), a.reloj())
	}
}

// leerCadaTanto lee Gatus al arrancar y después cada `cada`.
func (a *app) leerCadaTanto(ctx context.Context, cada time.Duration) {
	a.leer(ctx)
	t := time.NewTicker(cada)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.leer(ctx)
		}
	}
}

// leerDisponibilidad pide la disponibilidad de 30 días de cada sistema. Si
// falla para alguno, conserva el valor anterior: cambia despacio y no vale la
// pena que la fila parpadee.
func (a *app) leerDisponibilidad(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	anteriores := *a.disponibles.Load()
	nuevas := make(map[string]float64)
	var errPrimero error
	for _, ep := range a.ultima.Load().endpoints {
		if ep.Grupo != grupoSistemas || ep.Clave == "" {
			continue
		}
		v, err := a.gatus.disponibilidad(ctx, ep.Clave, "30d")
		if err != nil {
			if errPrimero == nil {
				errPrimero = err
			}
			if previo, ok := anteriores[ep.Clave]; ok {
				nuevas[ep.Clave] = previo
			}
			continue
		}
		nuevas[ep.Clave] = v
	}
	if errPrimero != nil {
		a.log.Debug("no se pudo leer alguna disponibilidad", "error", errPrimero)
	}
	a.disponibles.Store(&nuevas)
}

// leerDisponibilidadCadaTanto espera la primera lectura buena de estados (sin
// ella no hay claves que pedir; al arrancar la notebook, Gatus tarda un poco en
// responder) y después pide la disponibilidad cada `cada`.
func (a *app) leerDisponibilidadCadaTanto(ctx context.Context, espera, cada time.Duration) {
	for !a.ultima.Load().leidaAlguna {
		select {
		case <-ctx.Done():
			return
		case <-time.After(espera):
		}
	}
	a.leerDisponibilidad(ctx)
	t := time.NewTicker(cada)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.leerDisponibilidad(ctx)
		}
	}
}

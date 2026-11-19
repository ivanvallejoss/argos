package main

import (
	"fmt"
	"strings"
	"time"
)

// Vencimiento de dominios: chequeos del grupo "dominios", uno por día. No tienen
// tarjeta propia; aparecen en el cartel general solo cuando falta poco.

const grupoDominios = "dominios"

// Los chequeos corren cada 24 h: un resultado de más de dos días ya no cuenta.
const vigenciaDominios = 49 * time.Hour

type avisoDominio struct {
	nombre  string
	quedan  time.Duration
	conDias bool // Gatus dio el tiempo que falta (va en el texto de la condición que falló)
}

// avisosDeDominios devuelve los dominios cuyo último chequeo dice que vencen
// pronto. Una consulta al registro que no se pudo hacer (por ejemplo, durante
// un corte de internet) no es un aviso: Gatus la deja con 0s de margen.
// Que el sitio no responda tampoco importa: Gatus consulta el registro antes de
// pedir el sitio, y esos errores no cambian el tiempo que falta.
func avisosDeDominios(dominios []gatusEndpoint, ahora time.Time) []avisoDominio {
	var avisos []avisoDominio
	for _, d := range dominios {
		n := len(d.Resultados)
		if n == 0 {
			continue
		}
		ult := d.Resultados[n-1]
		if ult.Exito || ahora.Sub(ult.Momento) > vigenciaDominios {
			continue
		}
		quedan, ok := quedanSegunCondicion(ult.Condiciones)
		switch {
		case ok && quedan == 0:
			continue // la consulta al registro falló
		case !ok && len(ult.Errores) > 0:
			continue // sin el valor resuelto, los errores no dejan saber qué pasó
		}
		avisos = append(avisos, avisoDominio{nombre: d.Nombre, quedan: quedan, conDias: ok})
	}
	return avisos
}

// quedanSegunCondicion lee el tiempo que falta de una condición fallida como
// "[DOMAIN_EXPIRATION] (287h12m) > 360h" (formato de Gatus v5.38, sin ceros al final).
func quedanSegunCondicion(condiciones []gatusCondicion) (time.Duration, bool) {
	const prefijo = "[DOMAIN_EXPIRATION] ("
	for _, c := range condiciones {
		if c.Exito || !strings.HasPrefix(c.Condicion, prefijo) {
			continue
		}
		resto := strings.TrimPrefix(c.Condicion, prefijo)
		fin := strings.IndexByte(resto, ')')
		if fin < 0 {
			continue
		}
		if d, err := time.ParseDuration(resto[:fin]); err == nil {
			return d, true
		}
	}
	return 0, false
}

func (a avisoDominio) vence() string {
	if !a.conDias {
		return "vence pronto"
	}
	dias := int(a.quedan.Hours() / 24)
	switch {
	case a.quedan <= 0:
		return "venció"
	case dias == 0:
		return "vence en menos de 1 día"
	case dias == 1:
		return "vence en 1 día"
	}
	return fmt.Sprintf("vence en %d días", dias)
}

// generalDominios arma el cartel para uno o más dominios por vencer.
func generalDominios(avisos []avisoDominio) General {
	if len(avisos) == 1 {
		texto := avisos[0].vence()
		return General{EstadoFallando, "Con fallas: dominio de " + avisos[0].nombre, strings.ToUpper(texto[:1]) + texto[1:]}
	}
	nombres := make([]string, len(avisos))
	detalles := make([]string, len(avisos))
	for i, a := range avisos {
		nombres[i] = a.nombre
		detalles[i] = a.nombre + " " + a.vence()
	}
	return General{EstadoFallando, "Con fallas: dominios de " + strings.Join(nombres, ", "), strings.Join(detalles, " · ")}
}

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Solo los campos de la API de Gatus que usa el panel (Gatus v5):
//   GET /api/v1/endpoints/statuses             → estados y últimos resultados
//   GET /api/v1/endpoints/{clave}/uptimes/30d  → disponibilidad, de 0 a 1 en texto plano

type gatusResultado struct {
	HTTPStatus int       `json:"status"`   // 0 si no hubo respuesta HTTP (ping, DNS, sin conexión)
	Duracion   int64     `json:"duration"` // nanosegundos
	Exito      bool      `json:"success"`
	Momento    time.Time `json:"timestamp"`
	// "errors" trae hostnames e IPs: argos solo mira si hubo alguno, y ni ese
	// texto ni el de las condiciones salen nunca hacia la página.
	Errores     []string         `json:"errors"`
	Condiciones []gatusCondicion `json:"conditionResults"`
}

type gatusCondicion struct {
	Condicion string `json:"condition"` // si falló, con el valor resuelto: "[STATUS] (503) == 200"
	Exito     bool   `json:"success"`
}

type gatusEndpoint struct {
	Nombre     string           `json:"name"`
	Grupo      string           `json:"group"`
	Clave      string           `json:"key"` // grupo y nombre normalizados por Gatus; se usa para pedir la disponibilidad
	Resultados []gatusResultado `json:"results"`
}

type clienteGatus struct {
	base string
	http *http.Client
}

func nuevoClienteGatus(base string) *clienteGatus {
	return &clienteGatus{base: base, http: &http.Client{Timeout: 5 * time.Second}}
}

// estados pide los últimos `porEndpoint` resultados de cada chequeo.
func (c *clienteGatus) estados(ctx context.Context, porEndpoint int) ([]gatusEndpoint, error) {
	url := c.base + "/api/v1/endpoints/statuses?page=1&pageSize=" + strconv.Itoa(porEndpoint)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("gatus respondió %d", resp.StatusCode)
	}
	var endpoints []gatusEndpoint
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&endpoints); err != nil {
		return nil, fmt.Errorf("json de gatus: %w", err)
	}
	return endpoints, nil
}

// disponibilidad pide la fracción de chequeos exitosos de un período ("30d").
func (c *clienteGatus) disponibilidad(ctx context.Context, clave, periodo string) (float64, error) {
	u := c.base + "/api/v1/endpoints/" + url.PathEscape(clave) + "/uptimes/" + periodo
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("gatus respondió %d para la disponibilidad de %s", resp.StatusCode, clave)
	}
	cuerpo, err := io.ReadAll(io.LimitReader(resp.Body, 64))
	if err != nil {
		return 0, err
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(string(cuerpo)), 64)
	if err != nil || v < 0 || v > 1 {
		return 0, fmt.Errorf("disponibilidad inválida para %s: %q", clave, cuerpo)
	}
	return v, nil
}

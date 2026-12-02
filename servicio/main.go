// Argos: lee Gatus, resuelve los estados y sirve la página del panel para la
// tablet. Escucha solo en la notebook; `tailscale serve` lo publica por HTTPS
// dentro de la tailnet.
package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

const (
	cadaLecturaGatus          = 30 * time.Second
	esperaDisponibilidad      = 5 * time.Second // reintento hasta la primera lectura buena de estados
	cadaLecturaDisponibilidad = 5 * time.Minute
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	if err := correr(log); err != nil {
		log.Error("argos se detuvo", "error", err)
		os.Exit(1)
	}
}

func correr(log *slog.Logger) error {
	escucha := entorno("ARGOS_ESCUCHA", "127.0.0.1:8081")
	gatusURL := entorno("ARGOS_GATUS_URL", "http://127.0.0.1:8080")
	escuchaAvisos := entorno("ARGOS_AVISOS_ESCUCHA", "127.0.0.1:8082")
	botteroURL := entorno("ARGOS_BOTTERO_URL", "http://127.0.0.1:8095/send/alertas")
	if err := soloLoopback(escuchaAvisos); err != nil {
		return err
	}

	web, err := fs.Sub(webEmbebida, "web")
	if err != nil {
		return err
	}
	version, err := versionDe(web)
	if err != nil {
		return err
	}

	ctx, parar := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer parar()

	a := nuevaApp(nuevoClienteGatus(gatusURL), version, log)
	a.avisos = nuevosAvisos(botteroURL, log)
	go a.avisos.correr(ctx, a.reloj)
	go a.leerCadaTanto(ctx, cadaLecturaGatus)
	go a.leerDisponibilidadCadaTanto(ctx, esperaDisponibilidad, cadaLecturaDisponibilidad)

	srv := &http.Server{
		Addr:              escucha,
		Handler:           nuevoServidor(a, web),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	// Entrada de los avisos de Gatus: aparte de la del panel, para que
	// `tailscale serve` no la publique.
	srvAvisos := &http.Server{
		Addr:              escuchaAvisos,
		Handler:           nuevoServidorAvisos(a),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errServidor := make(chan error, 2)
	go func() { errServidor <- srv.ListenAndServe() }()
	go func() { errServidor <- srvAvisos.ListenAndServe() }()
	log.Info("argos escuchando", "direccion", escucha, "gatus", gatusURL, "version", version,
		"avisos", escuchaAvisos, "bottero", botteroURL)

	select {
	case err := <-errServidor:
		return err
	case <-ctx.Done():
	}
	apagar, cancelar := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelar()
	errAvisos := srvAvisos.Shutdown(apagar)
	if err := srv.Shutdown(apagar); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	if errAvisos != nil && !errors.Is(errAvisos, http.ErrServerClosed) {
		return errAvisos
	}
	return nil
}

// soloLoopback rechaza una dirección de avisos que no sea de la propia
// máquina: esa entrada no pide credenciales.
func soloLoopback(direccion string) error {
	host, _, err := net.SplitHostPort(direccion)
	if err != nil {
		return fmt.Errorf("ARGOS_AVISOS_ESCUCHA: %w", err)
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("ARGOS_AVISOS_ESCUCHA: %s no es una dirección de loopback", direccion)
	}
	return nil
}

func entorno(clave, porDefecto string) string {
	if v := os.Getenv(clave); v != "" {
		return v
	}
	return porDefecto
}

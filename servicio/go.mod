module github.com/ivanvallejoss/argos

go 1.24

// Versión de Go fija para el pipeline: con la misma versión, el mismo código da el mismo
// binario (ver Makefile, build). setup-go instala esta versión en el runner.
toolchain go1.27.4

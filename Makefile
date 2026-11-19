# Argos: probar, compilar y desplegar desde la máquina de desarrollo.
#
# SERVIDOR es el host SSH donde corren Gatus y argos. Va fuera del repo:
#   echo 'SERVIDOR = <host ssh>' > local.mk      (local.mk está en .gitignore)
# o en la línea de comandos:
#   make desplegar SERVIDOR=<host ssh>
#
# Cada paso por SSH pide la frase de la clave: con `ssh-add` al empezar la
# sesión se pide una sola vez.

-include local.mk

GATUS_VERSION ?= v5.38.0
BIN           := bin
DESTINO       := /tmp/argos

.DEFAULT_GOAL := ayuda
.PHONY: ayuda probar compilar compilar-gatus desplegar desplegar-config desplegar-gatus estado _servidor

ayuda:
	@echo "make probar            tests del servicio"
	@echo "make compilar          tests + binario bin/argos"
	@echo "make desplegar         compila, copia e instala argos en SERVIDOR y lo reinicia"
	@echo "make desplegar-config  copia gatus/config.yaml a SERVIDOR y reinicia Gatus"
	@echo "make desplegar-gatus   compila Gatus $(GATUS_VERSION), lo instala en SERVIDOR y lo reinicia"
	@echo "make estado            estado de los servicios y respuesta de argos en SERVIDOR"
	@echo ""
	@echo "SERVIDOR = $(if $(SERVIDOR),$(SERVIDOR),(sin definir: ver local.mk))"

probar:
	cd servicio && go vet ./... && go test ./...

compilar: probar
	mkdir -p $(BIN)
	cd servicio && CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o ../$(BIN)/argos .

compilar-gatus:
	mkdir -p $(BIN)
	CGO_ENABLED=0 GOBIN="$(CURDIR)/$(BIN)" go install github.com/TwiN/gatus/v5@$(GATUS_VERSION)

# /tmp se vacía en cada arranque del servidor: la carpeta se crea siempre.
desplegar: compilar _servidor
	ssh $(SERVIDOR) 'mkdir -p $(DESTINO)'
	scp $(BIN)/argos $(SERVIDOR):$(DESTINO)/
	ssh -t $(SERVIDOR) 'sudo install -m 0755 $(DESTINO)/argos /usr/local/bin/argos && sudo systemctl restart argos && systemctl --no-pager --lines=0 status argos'

desplegar-config: _servidor
	ssh $(SERVIDOR) 'mkdir -p $(DESTINO)'
	scp gatus/config.yaml $(SERVIDOR):$(DESTINO)/
	ssh -t $(SERVIDOR) 'sudo install -m 0644 $(DESTINO)/config.yaml /etc/gatus/config.yaml && sudo systemctl restart gatus && systemctl --no-pager --lines=0 status gatus'

desplegar-gatus: compilar-gatus _servidor
	ssh $(SERVIDOR) 'mkdir -p $(DESTINO)'
	scp $(BIN)/gatus $(SERVIDOR):$(DESTINO)/
	ssh -t $(SERVIDOR) 'sudo install -m 0755 $(DESTINO)/gatus /usr/local/bin/gatus && sudo systemctl restart gatus && systemctl --no-pager --lines=0 status gatus'

estado: _servidor
	ssh $(SERVIDOR) 'systemctl --no-pager --lines=0 status gatus argos; echo; curl -s http://127.0.0.1:8081/api/estado; echo'

_servidor:
	@test -n "$(SERVIDOR)" || { echo "Falta SERVIDOR: creá local.mk con 'SERVIDOR = <host ssh>' o usá 'make <objetivo> SERVIDOR=<host ssh>'."; exit 1; }

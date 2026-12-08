# Argos: contrato de verbos del pipeline y despliegue a mano desde la máquina de desarrollo.
#
# Verbos del pipeline. El workflow de GitHub Actions no hace otra cosa que llamar a estos cinco
# (ver README, "Pipeline"):
#
#   make lint     formato (gofmt) y go vet
#   make test     tests de argos
#   make build    binario bin/argos para el servidor: linux/amd64 sin AVX, sin el commit adentro
#   make deploy   publica bin/argos y gatus/config.yaml en el servidor (solo desde el runner)
#   make smoke    después del deploy, revisa lo que ve la pantalla
#
# A mano, desde la máquina de desarrollo: la salida de emergencia y lo que no pasa por el
# pipeline (el binario de Gatus). Necesitan SERVIDOR, el host SSH donde corren Gatus y argos,
# fuera del repo:
#   echo 'SERVIDOR = <host ssh>' > local.mk      (local.mk está en .gitignore)
# o en la línea de comandos: make desplegar SERVIDOR=<host ssh>
# Cada paso por SSH pide la frase de la clave: con `ssh-add` al empezar la sesión se pide una vez.

-include local.mk

SHELL       := bash
.SHELLFLAGS := -euo pipefail -c

GATUS_VERSION ?= v5.38.0
BIN           := bin
DESTINO       := /tmp/argos

# Para deploy y smoke. En el runner las carga el workflow; ninguna es secreta salvo la llave.
DEPLOY_USER ?=
DEPLOY_HOST ?=
DEPLOY_KEY  ?= $(HOME)/.ssh/argos-deploy
COMMIT      ?=
PANEL_HOST  ?=

.DEFAULT_GOAL := ayuda
.PHONY: ayuda lint test build deploy smoke compilar-gatus desplegar desplegar-config desplegar-gatus estado _servidor

ayuda:
	@echo "Pipeline:"
	@echo "  make lint             formato y go vet"
	@echo "  make test             tests de argos"
	@echo "  make build            binario bin/argos para el servidor"
	@echo "  make deploy           publica en el servidor (solo desde el runner)"
	@echo "  make smoke            revisa lo publicado (solo desde el runner)"
	@echo "A mano:"
	@echo "  make desplegar        lint + test + build, copia e instala argos en SERVIDOR y lo reinicia"
	@echo "  make desplegar-config copia gatus/config.yaml a SERVIDOR y reinicia Gatus"
	@echo "  make desplegar-gatus  compila Gatus $(GATUS_VERSION), lo instala en SERVIDOR y lo reinicia"
	@echo "  make estado           estado de los servicios, respuesta de argos y último commit publicado"
	@echo ""
	@echo "SERVIDOR = $(if $(SERVIDOR),$(SERVIDOR),(sin definir: ver local.mk))"

# --- Pipeline -------------------------------------------------------------------------------

lint:
	@cd servicio && sin_formato="$$(gofmt -l .)" && \
	  { [[ -z "$$sin_formato" ]] || { echo "lint: estos archivos necesitan gofmt:"; echo "$$sin_formato"; exit 1; }; }
	cd servicio && go vet ./...

test:
	cd servicio && go test ./...

# Sin el commit adentro (-buildvcs=false) y con rutas recortadas (-trimpath): un commit que no
# toca el código da exactamente el mismo binario, y el servidor no reinicia argos. GOAMD64=v1
# porque el i5-480M del servidor no tiene AVX.
build:
	mkdir -p $(BIN)
	cd servicio && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOAMD64=v1 \
	  go build -trimpath -buildvcs=false -ldflags='-s -w' -o ../$(BIN)/argos .

# La llave restringida no ejecuta lo que se le pide: el servidor recibe el commit como texto y
# corre /usr/local/bin/publicar-binario argos (deploy/publicar-binario en este repo), que toma
# el paquete por la entrada estándar.
deploy:
	@[[ -n "$(DEPLOY_USER)" && -n "$(DEPLOY_HOST)" ]] || { echo "deploy: faltan DEPLOY_USER y DEPLOY_HOST"; exit 1; }
	@[[ "$(COMMIT)" =~ ^[0-9a-f]{40}$$ ]] || { echo "deploy: COMMIT tiene que ser el hash completo de un commit"; exit 1; }
	@[[ -f "$(DEPLOY_KEY)" ]] || { echo "deploy: no está la llave $(DEPLOY_KEY)"; exit 1; }
	@[[ -f $(BIN)/argos ]] || { echo "deploy: falta $(BIN)/argos (make build)"; exit 1; }
	rm -rf $(BIN)/paquete && mkdir -p $(BIN)/paquete
	cp $(BIN)/argos gatus/config.yaml $(BIN)/paquete/
	tar -C $(BIN)/paquete -cf - argos config.yaml | \
	  ssh -i "$(DEPLOY_KEY)" -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=yes \
	      -o ConnectTimeout=20 "$(DEPLOY_USER)@$(DEPLOY_HOST)" "$(COMMIT)"

smoke:
	@PANEL_HOST="$(PANEL_HOST)" DEPLOY_HOST="$(DEPLOY_HOST)" bash chequeos/humo.sh

# --- A mano ---------------------------------------------------------------------------------

compilar-gatus:
	mkdir -p $(BIN)
	CGO_ENABLED=0 GOBIN="$(CURDIR)/$(BIN)" go install github.com/TwiN/gatus/v5@$(GATUS_VERSION)

# /tmp se vacía en cada arranque del servidor: la carpeta se crea siempre.
# Lo que se instala desde acá lo pisa el próximo push a main.
desplegar: lint test build _servidor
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
	ssh $(SERVIDOR) 'systemctl --no-pager --lines=0 status gatus argos; echo; curl -s http://127.0.0.1:8081/api/estado; echo; echo; echo "Último publicado por el pipeline: $$(cat /var/lib/publicar-binario/argos/publicado 2>/dev/null || echo ninguno)"'

_servidor:
	@test -n "$(SERVIDOR)" || { echo "Falta SERVIDOR: creá local.mk con 'SERVIDOR = <host ssh>' o usá 'make <objetivo> SERVIDOR=<host ssh>'."; exit 1; }

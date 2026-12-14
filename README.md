# Argos

Panel de monitoreo para una pantalla fija (una tablet vieja alcanza): muestra si tus sistemas funcionan y distingue
"se cayó un sistema" de "se cortó internet en casa" y de "no llego al servidor que mide".

Este README explica cómo está pensado y cómo replicarlo. El porqué de cada decisión está en `docs/decisiones.md`, y lo que pasó en el camino, en `docs/bitacora.md`.
La página llama "Notebook" al servidor de la casa que mide.

```
pantalla (navegador)
  └─ https://<servidor>.<tailnet>.ts.net  ── tailnet, puerto 443 ──┐
                                                                   ▼
servidor de la casa                                   tailscale serve (HTTPS)
                                                                   │
                                               argos 127.0.0.1:8081 (Go)
                                                                   │ cada 30 s
                                                  Gatus 127.0.0.1:8080 (SQLite)
                                                                   │ cada 60 s
                                  tus sistemas + dos controles de DNS hacia afuera
```

- **Gatus** solo mide. No usa su página propia ni escucha fuera del servidor.
- **argos** (Go, solo biblioteca estándar) lee a Gatus, resuelve los estados y sirve una página propia. A la
  pantalla le llegan estados ya resueltos: nunca direcciones ni mensajes de error de Gatus.
- **`tailscale serve`** publica argos por HTTPS solo dentro de la tailnet. Es lo único que escucha hacia afuera, y
  la pantalla solo tiene permitido ese puerto.
- **La página** no usa frameworks ni recursos externos, se actualiza cada 30 segundos y se instala como app.

## Archivos

| Ruta | Qué es |
|---|---|
| `gatus/config.yaml` | Chequeos de una instalación real, como ejemplo para adaptar. Va a `/etc/gatus/config.yaml`. |
| `deploy/gatus.service`, `deploy/argos.service` | Unidades de systemd con usuario efímero y endurecimiento. |
| `deploy/gatus.env.ejemplo` | Valores que no van al repo (IPs, direcciones). Va a `/etc/gatus/gatus.env`. |
| `servicio/` | argos, con la página embebida en `servicio/web/`. |
| `Makefile` | Los verbos del pipeline (`lint`, `test`, `build`, `deploy`, `smoke`) y el despliegue a mano. |
| `.github/workflows/publicar.yml` | El workflow que publica en cada push a `main`. Ver "Pipeline". |
| `deploy/publicar-binario` | El script de deploy que corre en el servidor. Va a `/usr/local/bin/publicar-binario`. |
| `deploy/publicar-binario.argos` | Las piezas que publica: binario de argos y config de Gatus. Va a `/etc/publicar-binario/argos`. |
| `deploy/publicar-binario.sudoers` | La regla que deja correr el script sin contraseña. Va a `/etc/sudoers.d/publicar-binario`. |
| `chequeos/humo.sh` | El smoke test que corre `make smoke`. |
| `docs/` | `bitacora.md` (lo que pasó, por fecha) y `decisiones.md` (qué se decidió y por qué). |

## Requisitos

- **Servidor:** Linux con systemd y Tailscale, conectado por cable (los chequeos salen de ahí; un wifi inestable
  da caídas falsas). No necesita Go ni Docker.
- **Máquina de desarrollo:** Go. Gatus v5.38.0 pide Go 1.26.3 o más nuevo, y argos fija la suya en la línea
  `toolchain` de `servicio/go.mod`; con `GOTOOLCHAIN=auto` (por defecto) Go baja solo la versión que haga falta.
- **Pantalla:** cualquier navegador moderno con Tailscale. Para instalar la página como app hace falta HTTPS,
  que lo da `tailscale serve`.

## Cómo se arman los chequeos

Gatus agrupa los chequeos, y argos entiende dos grupos:

- **`sistemas`:** una fila por chequeo, en orden alfabético por nombre. Puede ser HTTP, ping, TCP o cualquier
  tipo que soporte Gatus.
- **`control`:** chequeos hacia afuera de la red local. Si fallan todos, el panel muestra "Se cortó internet en
  casa" y no da los sistemas por caídos. Conviene que sean de dos proveedores distintos y que ninguno comparta
  infraestructura con tus sistemas (por ejemplo, no usar Cloudflare de control si tus sitios están detrás de
  Cloudflare).
- **`dominios`:** vencimiento de dominios con `[DOMAIN_EXPIRATION]`, cada 24 horas (Gatus no permite menos de 5
  minutos para esta condición, ni correr a una hora fija). No tienen fila: aparecen en el resumen del encabezado
  solo cuando el chequeo falla. Va el dominio registrado, sin subdominios, porque Gatus le pregunta al registro por
  el nombre exacto de la URL. Conviene que el chequeo tenga el mismo nombre que el sistema, porque así aparece en el
  resumen.

No uses `connectivity` de Gatus: cuando detecta que no hay internet saltea todas las mediciones, y el panel no
podría distinguir "sin internet" de "Gatus trabado".

Para vigilar un servidor por ping, su firewall tiene que aceptar ICMP desde la IP pública de la red donde está el
servidor de la casa. En Hetzner, por ejemplo:

```sh
hcloud firewall add-rule <firewall> --direction in --protocol icmp \
  --source-ips <IP pública de la casa>/32 --description "ping desde casa (argos)"
```

## 1. Compilar

```sh
echo 'SERVIDOR = <host ssh del servidor>' > local.mk     # fuera del repo, por .gitignore
make compilar-gatus     # bin/gatus
make lint test build    # formato, go vet, tests y bin/argos
```

Los dos binarios son estáticos (Gatus usa SQLite en Go puro) y no necesitan AVX: corren en máquinas viejas.

## 2. Instalar en el servidor

La primera vez se copia todo a mano; después alcanza con `make`.

```sh
ssh <servidor> mkdir -p /tmp/argos
scp bin/gatus bin/argos gatus/config.yaml deploy/* <servidor>:/tmp/argos/
```

En el servidor:

```sh
cd /tmp/argos
sudo install -m 0755 gatus argos /usr/local/bin/
sudo install -d -m 0755 /etc/gatus
sudo install -m 0644 config.yaml /etc/gatus/config.yaml
sudo install -m 0600 gatus.env.ejemplo /etc/gatus/gatus.env
sudoedit /etc/gatus/gatus.env
sudo install -m 0644 gatus.service argos.service /etc/systemd/system/
sudo systemd-analyze verify /etc/systemd/system/gatus.service /etc/systemd/system/argos.service
```

`systemd-analyze verify` no imprime nada si las unidades están bien. Si aparecen avisos de otras unidades del
sistema (por ejemplo, de `xfs_scrub`), no tienen que ver con estas.

El ping sin privilegios necesita que el grupo del servicio esté dentro de este rango:

```sh
sysctl net.ipv4.ping_group_range
# Si muestra "1 0":
echo 'net.ipv4.ping_group_range = 0 2147483647' | sudo tee /etc/sysctl.d/60-ping.conf && sudo sysctl --system
```

Arrancar y verificar:

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now gatus argos
sleep 90; curl -s http://127.0.0.1:8081/api/estado; echo
journalctl -u gatus -u argos -n 30 --no-pager
```

En el primer arranque, argos puede anotar "no se pudo leer Gatus" porque arranca un instante antes de que Gatus
abra su puerto; en la lectura siguiente aparece "Gatus responde de nuevo".

Para ver la página propia de Gatus mientras depurás: `ssh -L 8080:127.0.0.1:8080 <servidor>` y abrir
`http://localhost:8080`.

## 3. Publicar en la tailnet

1. Consola de Tailscale → DNS: MagicDNS activo y **HTTPS Certificates → Enable**. Los nombres de las máquinas y
   de la tailnet quedan en el registro público de certificados (solo los nombres: el acceso sigue restringido).
2. En el servidor:

   ```sh
   sudo tailscale serve --bg 8081
   tailscale serve status        # https://<servidor>.<tailnet>.ts.net/ → proxy http://127.0.0.1:8081
   ```

   `--bg` deja la configuración guardada y sobrevive reinicios. El certificado se pide y se renueva solo.

## 4. Política de Tailscale

La pantalla va con su propia etiqueta y solo puede llegar al 443 del servidor. Con `grants`:

```json
{ "src": ["tag:panel"], "dst": ["tag:homelab"], "ip": ["tcp:443"] }
```

Con `acls`:

```json
{ "action": "accept", "src": ["tag:panel"], "dst": ["tag:homelab:443"] }
```

Y su prueba en `tests`, que también confirma lo que tiene que quedar cerrado:

```json
{
  "src": "tag:panel",
  "accept": ["tag:homelab:443"],
  "deny": ["tag:homelab:22", "tag:homelab:8080", "tag:homelab:8081"]
}
```

Después de editar la política hay que guardarla en la consola: sin guardar, la pantalla no llega.

## 5. En la pantalla

1. Abrí `https://<servidor>.<tailnet>.ts.net` (el nombre, no la IP: el certificado es para el nombre).
2. Instalá la página como app desde el menú del navegador. En Firefox para Android, abierta como app no tiene barra
   de direcciones, pero las barras de Android quedan visibles; la página se adapta al alto que queda.
3. Si el nombre no resuelve en Firefox, revisá DNS sobre HTTPS: en protección aumentada o máxima consulta un
   servidor externo que no conoce los nombres de Tailscale.
4. **Aislamiento.** Desde la pantalla (por ejemplo, con Termux, que no resuelve nombres de Tailscale):

   ```sh
   curl -s -o /dev/null -w '%{http_code}\n' --max-time 10 \
     --resolve <servidor>.<tailnet>.ts.net:443:<IP Tailscale del servidor> \
     https://<servidor>.<tailnet>.ts.net/                 # 200
   nc -zvw3 <IP Tailscale del servidor> 22                # tiene que fallar
   ```

   `--resolve` conecta a la IP sin pasar por el DNS, pero manda el nombre del sitio en el saludo TLS (SNI). Pedir
   `https://<IP>/` directo no sirve, ni siquiera con `-k`: sin ese nombre, `tailscale serve` no sabe qué
   certificado presentar, corta el saludo y curl devuelve `000`.
5. **Corte de internet.** Con la WAN del router desconectada unos minutos, el panel tiene que pasar a "Se cortó
   internet en casa" sin mostrar nunca "Sin conexión con la notebook": la pantalla sigue llegando por la red local.
6. **Reinicio.** Después de reiniciar el servidor, el panel tiene que volver solo.

### Medir el costo de las animaciones

En pantallas con poco hardware conviene medir antes de agregar movimiento. Con el mismo brillo y la batería en un
nivel parecido, se registra temperatura y corriente unos 20–30 minutos con la página quieta y otros tantos con la
animación, y se comparan las medianas. En Android, desde Termux con Termux:API:

```sh
termux-wake-lock
for i in $(seq 1 25); do
  echo "$(date +%H:%M),$(termux-battery-status | jq -r '[.percentage, .temperature, .current] | @csv')"
  sleep 60
done | tee quieto.csv
termux-wake-unlock
```

## Cómo se lee el panel

Una fila por sistema, con su estado:

| Estado | Cuándo |
|---|---|
| arriba | la última medición salió bien |
| con fallas | falló la última, todavía no son 3 seguidas (por ejemplo: lento, o un corte de un minuto) |
| caído | 3 fallas seguidas, unos 3 minutos |
| sin datos | no hay medición de los últimos 3 minutos, o se cortó internet en casa |

Junto al estado va desde cuándo falla ("caído · hace 4 min"; si fallaron todas las mediciones del historial, "hace
más de 30 min") o, sin datos, el motivo. Después vienen el historial de los últimos 30 chequeos (una barra por
chequeo: verde salió bien, roja falló, gris corta sin medición), el tiempo de respuesta de la última medición si
salió bien, la disponibilidad de los últimos 30 días que calcula Gatus (truncada a dos decimales) y hace cuánto fue
el último chequeo.

La fila de la Notebook (el servidor que mide) no sale de un chequeo de Gatus (sería monitorearse a sí misma) y por
eso no tiene historial, latencia ni disponibilidad. La arma argos: "arriba" mientras Gatus tenga mediciones
recientes, con la edad de la última; pasa a "con fallas" si Gatus no responde o deja de medir.

Resumen del encabezado, en orden de prioridad:

1. **Sin conexión con la notebook**: la pantalla falló 2 pedidos seguidos. Lo decide la página; las filas quedan
   atenuadas con el último dato.
2. **La notebook no mide**: Gatus no responde, o su última medición tiene más de 3 minutos.
3. **Se cortó internet en casa**: fallaron todos los controles. Los sistemas pasan a "sin datos" y el indicador de
   internet, a "Sin internet".
4. **Sistemas caídos y con fallas**: el nombre si es uno solo ("*sistema* caído"), la cuenta si son más ("2 caídos").
5. **Dominio de … vence en …**, solo si no hay sistemas caídos ni con fallas. Si la consulta al registro no se pudo
   hacer (por ejemplo, en un corte de internet), no se muestra como aviso: se vuelve a consultar en 24 horas.
6. Al final, los sistemas **sin datos**.
7. **Todo arriba**, con la cuenta de filas.

Con algún sistema caído, toda la pantalla vira a bordó. El tema claro va de 7 a 20 h según el reloj de la pantalla
(`DIA_DESDE` y `DIA_HASTA` en `servicio/web/panel.js`), y cada 10 minutos el panel se corre hasta 4 px para que no
quede marcado en la pantalla.

Movimiento: los cambios de color son instantáneos y no hay animaciones constantes. Lo único que se anima son tres
parpadeos del estado de una fila al pasar a "caído", siempre activos.

La tipografía (Inter, licencia OFL) va embebida con la página en `servicio/web/fonts/`: la pantalla no pide nada
fuera del servidor.

Si la app se recarga con el servidor caído, una copia guardada de la página (service worker: solo la página, nunca
los datos) muestra "Sin conexión" en vez del error del navegador. Y cuando se despliega una versión nueva de la
página, la pantalla la detecta y se recarga sola.

## Avisos por WhatsApp

Opcional. Necesita [bottero](https://github.com/ivanvallejoss/bottero) en el mismo servidor, con su conector
encendido.

```
Gatus ── caída / recuperación ──▶ argos 127.0.0.1:8082 ── texto ──▶ bottero 127.0.0.1:8095 ──▶ WhatsApp
```

Gatus no manda mensajes: le avisa a argos cuando un sistema llega a 3 fallas seguidas y cuando se recupera
(2 éxitos seguidos), y argos decide qué le pide a bottero. La entrada de avisos escucha en una dirección aparte
de la del panel, solo de loopback, que `tailscale serve` no publica: la pantalla no llega ahí.

| Situación | Qué llega al chat |
|---|---|
| Un sistema se cae, con internet en casa | `🔴 CAÍDO · nombre` y la descripción de su alerta |
| Se recupera | `🟢 RECUPERADO · nombre` |
| Un sistema "se cae" durante un corte de internet en casa | Nada: argos retiene el aviso |
| Vuelve internet después de 3 minutos o más | Un mensaje con el horario del corte |
| Vuelve internet y una medición nueva lo sigue dando por caído | El `🔴 CAÍDO` retenido, aclarando que sigue caído después del corte |
| Vuelve internet y el sistema está bien | Nada más: el aviso retenido se descarta |

- **Si bottero no responde**, argos guarda el mensaje y reintenta cada 15 segundos. Un mensaje que esperó
  15 minutos o más sale con la hora del aviso adelante.
- **Tope:** 20 mensajes por hora. Pasado el tope sale un único mensaje que lo dice y el resto se descarta
  (queda en el log) hasta que baje el ritmo. Está en `topePorHora`, en `servicio/avisos.go`.
- **Todo en memoria:** un reinicio de argos pierde los avisos retenidos y los que esperaban a bottero. Un
  deploy solo reinicia argos si cambió su binario (ver "Pipeline", "Qué se pierde al publicar").
- **Direcciones:** `ARGOS_AVISOS_ESCUCHA` (por defecto `127.0.0.1:8082`) y `ARGOS_BOTTERO_URL` (por defecto
  `http://127.0.0.1:8095/send/alertas`), con `systemctl edit argos`.

Para encenderlo:

1. En bottero (`/etc/bottero/config.json`): el destino `alertas` en `destinations` y la sección `connector` con
   `"listen": "127.0.0.1:8095"`. Después `sudo -u bottero /usr/local/bin/bottero check` y
   `sudo systemctl restart bottero`.
2. Publicar argos y la config: un push a `main` (el pipeline hace las dos en orden), o a mano `make desplegar` y
   después `make desplegar-config`. Argos primero, para que Gatus encuentre la entrada.
3. Probar en el servidor sin esperar una caída:

   ```sh
   curl -i -d '{"estado":"TRIGGERED","nombre":"Prueba","descripcion":"Aviso de prueba"}' http://127.0.0.1:8082/aviso
   curl -i -d '{"estado":"RESOLVED","nombre":"Prueba","descripcion":""}' http://127.0.0.1:8082/aviso
   journalctl -u argos -u bottero -n 20 --no-pager
   ```

   Tienen que responder `202` y llegar los dos mensajes.

Para sumarle avisos a un sistema: el bloque `alerts` con `type: custom` y su `description` en su entrada de
`gatus/config.yaml`. La descripción no puede llevar comillas dobles ni barras invertidas.

## Mantenimiento

Con el pipeline andando, publicar argos o la config es pushear a `main`. Lo demás es a mano, desde la máquina de
desarrollo:

| Comando | Qué hace |
|---|---|
| `make lint test` | formato, go vet y tests de argos, lo mismo que revisa el pipeline |
| `make desplegar` | salida de emergencia: prueba, compila, copia e instala argos en el servidor y lo reinicia |
| `make desplegar-config` | salida de emergencia: copia `gatus/config.yaml` al servidor y reinicia Gatus |
| `make desplegar-gatus` | compila la versión de Gatus del Makefile, la instala y la reinicia (no pasa por el pipeline) |
| `make estado` | estado de los servicios, respuesta de argos y último commit publicado por el pipeline |

Lo que se instala a mano lo pisa el próximo push a `main`.

- **Agregar un sistema:** una entrada en `gatus/config.yaml` con `group: sistemas` y push a `main`. La fila
  aparece sola; con más de 5, las filas se achican para entrar en la pantalla.
- **Cambiar valores de `/etc/gatus/gatus.env`:** editar en el servidor y `sudo systemctl restart gatus` (Gatus
  relee `config.yaml` solo, pero las variables de entorno las lee al arrancar).
- **Logs:** `journalctl -u gatus -u argos`. Gatus está en `WARN` para no escribir cada chequeo en el disco.
- `/tmp` se vacía en cada arranque del servidor: los objetivos de `make` crean `/tmp/argos` cada vez.

## Pipeline

Plantilla de deploy "binario compilado en el runner": GitHub Actions prueba y compila argos, y el binario viaja
al servidor junto con `gatus/config.yaml`. El servidor sigue sin necesitar Go. El binario de Gatus y las unidades
de systemd no pasan por acá: van a mano (ver "Mantenimiento").

### Verbos

El workflow no hace otra cosa que llamar al `Makefile`:

| Verbo | Qué hace en Argos |
|---|---|
| `make lint` | `gofmt` y `go vet`. |
| `make test` | Los tests de argos. |
| `make build` | `bin/argos` para linux/amd64 sin AVX, sin el commit adentro y con la versión de Go de `servicio/go.mod`. |
| `make deploy` | Le pasa el commit y el paquete (binario y config) al servidor con la llave restringida. Lo corre el runner; mientras la llave esté en la máquina de desarrollo, sirve para probarla. |
| `make smoke` | Pide la página por la tailnet, igual que la pantalla, y la compara con el commit. |

Orden en cada push a `main`: lint, test y build → deploy → smoke. Un deploy a la vez. Si mientras tanto `main`
avanzó, el run no publica y lo dice en el log: lo publica el run del commit más nuevo.

### Cómo llega al servidor

1. El runner entra a la tailnet como nodo efímero con `tag:ci`, por una identidad federada de Tailscale que solo
   acepta workflows de este repo en `main`. La política le deja llegar al 22 del servidor (deploy) y al 443
   (smoke).
2. Se conecta con una llave que, en `~/.ssh/authorized_keys` del servidor, solo puede correr
   `sudo -n /usr/local/bin/publicar-binario argos`. Una regla de sudo deja correr justo ese comando sin contraseña.
   El commit le llega como texto y el paquete por la entrada estándar.
3. `publicar-binario` revisa el paquete, lo compara con lo instalado y reemplaza solo lo que cambió, guardando
   una copia de lo anterior. Reinicia argos y después Gatus, y espera a que cada uno conteste en su puerto local.
   Si alguno no arranca, vuelve las dos piezas a la copia anterior y el run queda en rojo.
4. `make smoke`, desde el runner y por `tailscale serve`: cada archivo de la página tiene que ser el del commit,
   la Notebook tiene que decir "Gatus al día" y las filas tienen que ser exactamente los sistemas de
   `gatus/config.yaml`. No revisa que los sistemas estén bien: un sistema caído no es una falla del deploy.

### Qué se pierde al publicar

- argos se reinicia solo si cambió su binario. Como se compila sin el commit adentro y con la versión de Go fija,
  un push que solo toca los docs o la config da el mismo binario.
- Cuando se reinicia, pierde lo que tiene en memoria (ver "Avisos por WhatsApp"). El pipeline no llega al
  servidor durante un corte de internet en casa, así que los avisos retenidos solo están en juego en los minutos
  justo después de que vuelve.
- Si Gatus avisa una recuperación justo en el segundo en que argos se reinicia, se pierde: Gatus no la reintenta.
  Una caída no se pierde: Gatus la reintenta en el chequeo siguiente.
- Reiniciar Gatus no duplica ni pierde avisos: guarda las alertas disparadas en su base.

### Preparar el servidor

Una sola vez. Desde la máquina de desarrollo, en el repo:

```sh
scp deploy/publicar-binario deploy/publicar-binario.argos deploy/publicar-binario.sudoers <usuario>@<servidor>:/tmp/
```

Con el usuario escrito: si el alias de SSH no define `User`, `ssh` entra con el usuario local de la máquina de
desarrollo, y el servidor lo rechaza.

En el servidor (el archivo de sudo trae el usuario de una instalación real: cambialo por el tuyo):

```sh
cd /tmp
sudo install -o root -g root -m 0755 publicar-binario /usr/local/bin/publicar-binario
sudo install -d -m 0755 /etc/publicar-binario
sudo install -o root -g root -m 0644 publicar-binario.argos /etc/publicar-binario/argos
sudo visudo -cf publicar-binario.sudoers && \
  sudo install -o root -g root -m 0440 publicar-binario.sudoers /etc/sudoers.d/publicar-binario
rm publicar-binario publicar-binario.argos publicar-binario.sudoers
```

El nombre instalado de la regla de sudo no puede llevar punto: sudo ignora esos archivos.

La llave del runner se crea en la máquina de desarrollo, sin frase:

```sh
ssh-keygen -t ed25519 -N '' -C 'github-actions argos' -f ~/.ssh/argos-deploy
```

Y su parte pública va al `~/.ssh/authorized_keys` del usuario en el servidor, con la restricción adelante. No con
`ssh-copy-id`, que la agrega sin restricción:

```sh
printf 'restrict,command="/usr/bin/sudo -n /usr/local/bin/publicar-binario argos" %s\n' "$(cat ~/.ssh/argos-deploy.pub)" \
  | ssh <usuario>@<servidor> 'f=~/.ssh/authorized_keys; [ -z "$(tail -c1 "$f")" ] || echo >> "$f"; cat >> "$f"'
```

Antes de agregar, el comando se asegura de que el archivo termine en salto de línea: si no, `cat >>` pega la llave
al final de la última línea, sshd la lee como parte del comentario de la llave anterior y no da ningún error.
Para comprobar que quedó, en el servidor:

```sh
ssh-keygen -lf ~/.ssh/authorized_keys     # tiene que aparecer la huella de argos-deploy.pub, con "github-actions argos"
```

Pruebas desde la máquina de desarrollo, con la llave nueva:

```sh
ssh -i ~/.ssh/argos-deploy -o IdentitiesOnly=yes <usuario>@<IP de Tailscale> 'id'
# tiene que frenar con "se esperaba el hash completo de un commit": id nunca se ejecuta
make build
make deploy DEPLOY_USER=<usuario> DEPLOY_HOST=<IP de Tailscale> COMMIT=$(git rev-parse HEAD)
# publica de verdad; repetido, tiene que decir "ninguna pieza cambió"
```

`make deploy` necesita la huella del servidor en `~/.ssh/known_hosts` (ver `DEPLOY_KNOWN_HOSTS` más abajo).

### Tailscale

En la política, la regla de los runners y su prueba:

```json
{ "src": ["tag:ci"], "dst": ["tag:homelab"], "ip": ["tcp:22", "tcp:443"] }
```

```json
{
  "src": "tag:ci",
  "proto": "tcp",
  "accept": ["tag:homelab:22", "tag:homelab:443"],
  "deny": ["tag:homelab:8080", "tag:homelab:8081", "tag:homelab:8082"]
}
```

Y una identidad federada para este repo (Settings → Trust credentials → OpenID Connect):

- Issuer: GitHub (`https://token.actions.githubusercontent.com`).
- Subject: `repo:<usuario>@<id usuario>/<repo>@<id repo>:ref:refs/heads/main`. Si el repo es público, los dos IDs
  salen de un solo pedido:
  `curl -s https://api.github.com/repos/<usuario>/<repo> | jq '{usuario: .owner.id, repo: .id}'`.
- Scope **Auth Keys → Write** con el tag `tag:ci`. Con solo lectura, la entrada falla igual que con un Subject mal
  escrito.

### Secretos y variables

En Settings → Secrets and variables → Actions, como valores del repositorio (no de un environment: un
environment cambia lo que dice el token de GitHub y Tailscale lo rechaza).

| Nombre | Tipo | Qué es |
|---|---|---|
| `TS_OAUTH_CLIENT_ID` | secreto | Client ID de la identidad federada de Tailscale |
| `TS_AUDIENCE` | secreto | Audience de esa identidad |
| `DEPLOY_SSH_KEY` | secreto | Llave privada restringida del runner |
| `DEPLOY_USER` | variable | Usuario del servidor |
| `DEPLOY_HOST` | variable | IP de Tailscale del servidor |
| `DEPLOY_KNOWN_HOSTS` | variable | Huella pública del servidor (`IP ssh-ed25519 ...`) |
| `PANEL_HOST` | variable | Nombre del servidor en la tailnet (`<servidor>.<tailnet>.ts.net`) |

- **`DEPLOY_SSH_KEY`:** el contenido entero de `~/.ssh/argos-deploy`, con las líneas `-----BEGIN` y `-----END`.
  Cuando el primer run sale en verde, borrá la llave privada de la máquina de desarrollo: queda solo en GitHub, y
  `make desplegar` usa tu llave de siempre. Para rotarla, se crea una nueva y se reemplaza su línea en el servidor.
- **`DEPLOY_KNOWN_HOSTS`:** la huella se pide por la red y se compara con la que el servidor tiene en disco, para
  confirmar que contestó el servidor:

  ```sh
  ssh-keyscan -t ed25519 <IP de Tailscale> 2>/dev/null | tee ~/argos-known-hosts | ssh-keygen -lf -   # máquina de desarrollo
  ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub                                                  # servidor
  ```

  Si los dos `SHA256:...` coinciden, el contenido de `~/argos-known-hosts` es el valor.
- **`PANEL_HOST`:** el nombre que muestra `tailscale serve status` en el servidor, sin `https://` ni barra final.
  `tailscale serve` elige el certificado por ese nombre.
- Los nombres tienen que ser exactamente estos: si el workflow pide uno que no existe, GitHub le pasa un valor
  vacío sin avisar.

Si el repo es público, los logs de Actions también: los scripts solo imprimen nombres de piezas, de servicios y
de sistemas, nunca la respuesta de argos ni logs del servidor. La IP y el nombre de la tailnet sí aparecen; el
nombre ya es público por el registro de certificados (ver "Publicar en la tailnet").

### Si cambiás `deploy/publicar-binario` o su lista

La copia que corre está instalada en el servidor, con root como dueño; la del repo es la fuente. Un push no la
actualiza: reinstalala como en "Preparar el servidor".

### Si algo falla

- **Entrar a la tailnet:** la acción de Tailscale solo dice "sudo failed with exit code 1". Mirá la identidad
  federada en la consola: si el Subject no coincide, lo muestra ahí. Si no, revisá Auth Keys → Write con
  `tag:ci` y que los dos secretos sean los de esa identidad.
- **Lint, test o build:** no se publicó nada. El log dice qué falló.
- **Deploy, "quedó todo como estaba":** el script volvió a la versión anterior. En el servidor,
  `journalctl -u <servicio>` dice por qué no arrancó la nueva.
- **Deploy, "la vuelta atrás no terminó bien":** revisalo a mano. Las copias anteriores están en
  `/var/lib/publicar-binario/argos/anterior/`.
- **Smoke:** lo nuevo ya está publicado. Si faltan filas, Gatus no está leyendo la config nueva
  (`journalctl -u gatus`). Para volver atrás: `git revert` del commit y push, que pasa por el mismo pipeline.
- **A mano, como antes:** `make desplegar` y `make desplegar-config`.

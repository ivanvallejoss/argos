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
| `Makefile` | Probar, compilar y desplegar desde la máquina de desarrollo. |
| `docs/` | `bitacora.md` (lo que pasó, por fecha) y `decisiones.md` (qué se decidió y por qué). |

## Requisitos

- **Servidor:** Linux con systemd y Tailscale, conectado por cable (los chequeos salen de ahí; un wifi inestable
  da caídas falsas). No necesita Go ni Docker.
- **Máquina de desarrollo:** Go. Gatus v5.38.0 pide Go 1.26.3 o más nuevo; con `GOTOOLCHAIN=auto` (por defecto)
  Go baja solo la versión que haga falta.
- **Pantalla:** cualquier navegador moderno con Tailscale. Para instalar la página como app hace falta HTTPS,
  que lo da `tailscale serve`.

## Cómo se arman los chequeos

Gatus agrupa los chequeos, y argos entiende dos grupos:

- **`sistemas`:** una tarjeta por chequeo, en orden alfabético por nombre. Puede ser HTTP, ping, TCP o cualquier
  tipo que soporte Gatus.
- **`control`:** chequeos hacia afuera de la red local. Si fallan todos, el panel muestra "Se cortó internet en
  casa" y no da los sistemas por caídos. Conviene que sean de dos proveedores distintos y que ninguno comparta
  infraestructura con tus sistemas (por ejemplo, no usar Cloudflare de control si tus sitios están detrás de
  Cloudflare).
- **`dominios`:** vencimiento de dominios con `[DOMAIN_EXPIRATION]`, cada 24 horas (Gatus no permite menos de 5
  minutos para esta condición, ni correr a una hora fija). No tienen tarjeta: aparecen en el cartel general solo
  cuando el chequeo falla. Va el dominio registrado, sin subdominios, porque Gatus le pregunta al registro por el
  nombre exacto de la URL. Conviene que el chequeo tenga el mismo nombre que el sistema, porque así aparece en el
  cartel.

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
make compilar           # tests + bin/argos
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

En pantallas con poco hardware conviene medir antes de agregar movimiento. La página tiene dos modos, para abrir en
una pestaña común (la app siempre abre `/`):

- `/?medir=quieto`: sin animaciones ni transiciones.
- `/?medir=animado`: el punto del pie late sin parar.

Con el mismo brillo y la batería en un nivel parecido, se registra temperatura y corriente unos 20–30 minutos en
cada modo y se comparan las medianas. En Android, desde Termux con Termux:API:

```sh
termux-wake-lock
for i in $(seq 1 25); do
  echo "$(date +%H:%M),$(termux-battery-status | jq -r '[.percentage, .temperature, .current] | @csv')"
  sleep 60
done | tee quieto.csv
termux-wake-unlock
```

## Cómo se lee el panel

Tarjetas de los sistemas:

| Estado | Cuándo |
|---|---|
| Funciona | la última medición salió bien |
| Con fallas | falló la última, todavía no son 3 seguidas (por ejemplo: lento, o un corte de un minuto) |
| Caído | 3 fallas seguidas, unos 3 minutos |
| Sin dato | no hay medición de los últimos 3 minutos, o se cortó internet en casa |

Cada tarjeta muestra el detalle de la última medición (código HTTP y tiempo, o "Sin respuesta"), hace cuánto fue,
la disponibilidad de los últimos 7 días que calcula Gatus y el historial de las últimas 20 mediciones.

La tarjeta de la Notebook (el servidor que mide) no sale de un chequeo de Gatus (sería monitorearse a sí misma) y
por eso no tiene historial.
La arma argos: "Gatus al día" mientras Gatus tenga mediciones recientes, con la edad de la última; pasa a
"Con fallas" si Gatus no responde o deja de medir.

Cartel general, en orden de prioridad:

1. **Sin conexión con la notebook**: la pantalla falló 2 pedidos seguidos. Lo decide la página.
2. **La notebook no está midiendo**: Gatus no responde, o su última medición tiene más de 3 minutos.
3. **Se cortó internet en casa**: fallaron todos los controles. Los sistemas pasan a "Sin dato".
4. **Caído: …** / **Con fallas: …** de los sistemas.
5. **Con fallas: dominio de …**, con los días que faltan. Si la consulta al registro no se pudo hacer (por ejemplo,
   en un corte de internet), no se muestra como aviso: se vuelve a consultar en 24 horas.
6. **Todo funciona**

Movimiento: transiciones de color de 0,3 s solo cuando cambia un estado, y tres parpadeos del texto al pasar a
"Caído", siempre activos. La única animación constante (el punto del pie) corre solo durante 2,5 minutos después de
un toque (`INACTIVIDAD_MS` en `servicio/web/panel.js`).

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
- **Todo en memoria:** un reinicio de argos pierde los avisos retenidos y los que esperaban a bottero.
- **Direcciones:** `ARGOS_AVISOS_ESCUCHA` (por defecto `127.0.0.1:8082`) y `ARGOS_BOTTERO_URL` (por defecto
  `http://127.0.0.1:8095/send/alertas`), con `systemctl edit argos`.

Para encenderlo:

1. En bottero (`/etc/bottero/config.json`): el destino `alertas` en `destinations` y la sección `connector` con
   `"listen": "127.0.0.1:8095"`. Después `sudo -u bottero /usr/local/bin/bottero check` y
   `sudo systemctl restart bottero`.
2. `make desplegar` y después `make desplegar-config`: argos primero, para que Gatus encuentre la entrada.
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

| Comando | Qué hace |
|---|---|
| `make probar` | tests de argos |
| `make desplegar` | compila, copia e instala argos en el servidor y lo reinicia |
| `make desplegar-config` | copia `gatus/config.yaml` al servidor y reinicia Gatus |
| `make desplegar-gatus` | compila la versión de Gatus del Makefile, la instala y la reinicia |
| `make estado` | estado de los servicios y respuesta de argos |

- **Agregar un sistema:** una entrada en `gatus/config.yaml` con `group: sistemas` y `make desplegar-config`. La
  tarjeta aparece sola.
- **Cambiar valores de `/etc/gatus/gatus.env`:** editar en el servidor y `sudo systemctl restart gatus` (Gatus
  relee `config.yaml` solo, pero las variables de entorno las lee al arrancar).
- **Logs:** `journalctl -u gatus -u argos`. Gatus está en `WARN` para no escribir cada chequeo en el disco.
- `/tmp` se vacía en cada arranque del servidor: los objetivos de `make` crean `/tmp/argos` cada vez.

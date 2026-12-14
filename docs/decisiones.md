# Decisiones de Argos

Una entrada por decisión: qué se decidió, por qué y qué se descartó. Lo que pasó en el camino está en `bitacora.md`.

## El servicio vive en la HP, no en el VPS

**Decisión.** Gatus y argos corren en la HP (mi homelab), no en el VPS que sirve ivanvallejos.dev.

**Por qué.** Un sistema no se monitorea desde sí mismo: si el VPS se cae, se lleva el monitoreo con él. Además, la
tablet es un equipo no confiable, y así nunca necesita acceso a producción.

**Descartado.** Correrlo en el VPS.

## Gatus mide; la página es propia

**Decisión.** Gatus solo hace los chequeos y entrega los datos en JSON. argos, un servicio en Go escrito solo con la
biblioteca estándar, los lee, resuelve los estados y sirve una página propia.

**Por qué.** La página de estado de Gatus no está pensada para una pantalla de 7" y 1 GB de RAM. Con un JSON propio, la
página no depende del formato de Gatus, y la tablet recibe estados ya resueltos: nunca direcciones ni mensajes de error.

**Descartado.** Usar la página de estado de Gatus.

## Gatus como binario, sin Docker

**Decisión.** Gatus corre como binario con su propia unidad de systemd, igual que argos. Lo compilo en la Yoga porque
Gatus no publica binarios oficiales, y copio el resultado a la HP.

**Por qué.** La HP tiene 3,3 GiB de RAM útiles y disco mecánico: un demonio de Docker es una capa más que no aporta. Los
binarios de Go no usan AVX, que el i5-480M no tiene. Y así la HP no necesita Go ni Docker instalados.

**Descartado.** Docker en la HP; compilar en la HP.

## HTTPS con `tailscale serve`, en un solo puerto

**Decisión.** Gatus y argos escuchan solo dentro de la HP. `tailscale serve` publica argos por HTTPS en el puerto 443,
únicamente dentro de la tailnet, con un certificado de Let's Encrypt para el nombre de la máquina.

**Por qué.** Firefox solo deja instalar la página como app si se sirve por HTTPS. Con `tailscale serve` no hace falta
comprar un dominio, el certificado se pide y se renueva solo, y lo único que escucha hacia afuera es ese puerto. El
costo es que los nombres de la máquina y de la tailnet quedan en el registro público de certificados; el acceso sigue
restringido por Tailscale.

**Descartado.** HTTP simple por la IP de Tailscale: sin HTTPS no hay app ni pantalla sin barra de direcciones.

## Una sola regla para la tablet, con su prueba

**Decisión.** La tablet tiene la etiqueta `tag:panel` y una única regla: puede ir al 443 de `tag:homelab`. La política
tiene una prueba que confirma eso y que el SSH de la HP, los puertos internos y el VPS quedan cerrados para ella.

**Por qué.** Es un equipo sin actualizaciones de seguridad: tiene que ver lo mínimo indispensable. La prueba hace que
Tailscale rechace cualquier cambio que abra de más.

## Cómo se chequea cada sistema

**Decisión.** ivanvallejos.dev y Bricka se chequean con un pedido HTTPS que tiene que responder 200 dentro de un tiempo
máximo (3 s y 5 s). El VPS, con un ping directo a su IP pública, para lo que agregué en su firewall de Hetzner una regla
que acepta ping solo desde la IP de mi casa. Todo cada 60 segundos.

**Por qué.** El pedido HTTPS dice si el servicio responde; el ping, si la máquina está. Con los dos se distingue un
servicio caído de un servidor caído.

**Descartado.** Deducir el estado del VPS de los errores de Cloudflare: un nginx detenido se vería igual que un servidor
apagado.

## Cómo se distingue "se cortó internet en casa"

**Decisión.** Dos chequeos de control hacia afuera: consultas DNS a Google (8.8.8.8) y a Quad9 (9.9.9.9), por nombres
cuyo DNS es del mismo dueño (google.com y wikipedia.org). El panel muestra "Se cortó internet en casa" solo si fallan
los dos, y en ese caso los sistemas pasan a "Sin dato" en vez de "Caído".

**Por qué.** Dos proveedores distintos evitan que la caída de uno se lea como un corte en casa. Ninguno es Cloudflare,
porque dos de los sistemas están detrás de Cloudflare: una caída de Cloudflare no debe parecer un corte de internet.

**Descartado.** El detector de conectividad propio de Gatus: cuando no hay internet, saltea todas las mediciones, y el
panel no podría distinguir "sin internet" de "Gatus trabado".

## La notebook no se chequea a sí misma

**Decisión.** La fila de la Notebook no sale de un chequeo de Gatus. La arma argos: "arriba" mientras haya mediciones
recientes, y "con fallas" si Gatus no responde o deja de medir. No tiene historial, latencia ni disponibilidad. "Sin
conexión con la notebook" lo decide la página, cuando fallan dos pedidos seguidos.

**Por qué.** Monitorearse a sí misma no prueba nada: si la HP se cae, no queda nadie para avisarlo. El único que puede
notar que la HP no responde es el que está del otro lado, la tablet.

## Cuándo un sistema está caído

**Decisión.** Con una falla, el sistema pasa a "Con fallas"; con tres seguidas (unos 3 minutos), a "Caído". Una
medición de más de 3 minutos ya no cuenta.

**Por qué.** Un corte de un minuto o una respuesta lenta no son una caída, pero tampoco se esconden: se ven en ámbar
mientras se confirman.

## Movimiento en la página

**Decisión.** Los cambios de color son instantáneos, incluido el paso de toda la pantalla al tema de alerta. Lo único
que se anima son tres parpadeos del estado de una fila cuando pasa a "caído", siempre activos. El corrimiento contra
la retención de imagen (hasta 4 px cada 10 minutos) es un salto, sin transición. No hay animaciones constantes.

**Por qué.** Lo medí: con animación constante, la tablet se estabilizó 2 °C más caliente y con un 14% más de corriente.
Lo único que tiene que llamar la atención es una caída, y los parpadeos van a saltos, sin cuadros intermedios: en una
tablet que dibuja por software son seis cambios y no una animación entera. El rediseño sacó la única animación
constante, el punto que latía en el pie, y con ella la regla de frenarla 2,5 minutos después de un toque.

**Descartado.** Animaciones permanentes; transiciones de color al cambiar de estado (en esta tablet, pasar toda la
pantalla al tema de alerta con transición es redibujarla entera durante varios cuadros); detectar la bajada de brillo
de la pantalla (ningún navegador se lo informa a una página).

## La página se cuida sola

**Decisión.** Un service worker guarda la página (nunca los datos) y la página se recarga sola cuando detecta una versión
nueva.

**Por qué.** Con 1 GB de RAM, Android cierra Firefox seguido. Si se reabre con la HP caída, la copia guardada muestra
"Sin conexión con la notebook" en vez del error del navegador. Y después de un despliegue no hace falta tocar la tablet.

## Una fila por sistema

**Decisión.** El panel pasó de tarjetas a una fila por sistema, con el diseño "Tablero" sobre el sistema Nocturne.
Cada fila muestra nombre y estado, el historial, la latencia, la disponibilidad y hace cuánto fue el último chequeo.
Arriba van un resumen de una línea, el indicador de internet y la hora. De 7 a 20 h, según el reloj de la tablet, usa
el tema claro. Con algún sistema caído, toda la pantalla vira a bordó; "con fallas" sigue siendo un cuarto estado, en
ámbar, que no la tiñe. La tipografía, Inter, va embebida en argos.

**Por qué.** Quería un estilo más a mi gusto antes de sumar los datos de cada sistema, pensado para leerse de cerca, a
menos de un metro. Las tarjetas apilaban de forma desordenada cada sistema nuevo que sumaba; en filas, cada uno ocupa
su renglón con las mismas columnas que los demás. El tema claro se lee mejor de día, cuando la habitación recibe
bastante luz natural. "Con fallas" se queda por lo mismo que en "Cuándo un sistema está caído": una falla suelta no es
una caída, pero tampoco se esconde. Con la tipografía embebida, la tablet no le pide nada a nadie fuera de la notebook.

## Historial de la última media hora

**Decisión.** Cada fila muestra sus últimos 30 chequeos, una barra por chequeo: verde si salió bien, roja si falló, gris
y corta si todavía no hay medición. Con chequeos cada 60 segundos, es la última media hora. argos le pide a Gatus una
medición más de las que muestra: si fallaron todas, la caída empezó antes del historial y la fila dice "hace más de
30 min".

**Por qué.** Una barra por chequeo es el cambio mínimo: no hay que agrupar mediciones ni tocar la configuración de
Gatus, que guarda 100 por chequeo. Cada barra es una medición real y no un resumen de varias.

**Descartado.** Las dos horas del diseño, en 30 barras de 4 minutos: a una medición por minuto son 120, más de las 100
que guarda Gatus, y cada barra tendría que resumir cuatro chequeos.

## El resumen lo arma argos

**Decisión.** El resumen del encabezado lo sigue redactando argos: manda el texto en tramos, cada uno con su tono, y la
página solo los pinta. Orden: la notebook no mide, corte de internet, sistemas caídos y con fallas (o, si no hay,
dominios por vencer) y al final los sistemas sin datos. Con todo bien dice "Todo arriba" y la cuenta de filas. "Sin
conexión con la notebook" lo sigue decidiendo la página.

**Por qué.** Hay tres avisos que no tienen fila y que solo argos puede dar: un dominio por vencer, la notebook que no
mide y el corte de internet. Armando el resumen con las filas, la página no podría mostrarlos. Además, la tablet sigue
recibiendo estados ya resueltos, como en "Gatus mide; la página es propia".

## Disponibilidad de 30 días en cada fila

**Decisión.** Cada fila muestra la disponibilidad de los últimos 30 días que calcula Gatus, pedida cada 5 minutos y
truncada a dos decimales. Reemplaza a la de 7 días con un decimal.

**Por qué.** En el diseño de filas, la disponibilidad tiene su propia columna y ya no carga la tarjeta, así que puede
cubrir un período más largo. Con 30 días hacen falta dos decimales: con uno solo, una falla de un minuto y cuarenta
fallas se verían igual, 99,9%. Truncar sigue evitando que 99,996% se muestre como 100%.

**Descartado.** Seguir con 7 días y un decimal.

## Vencimiento de dominios

**Decisión.** Un chequeo por dominio cada 24 horas, que avisa cuando faltan menos de 15 días. No tiene fila: aparece en
el resumen del encabezado, solo si no hay sistemas caídos ni con fallas. Una consulta al registro que no se pudo hacer
no cuenta como aviso.

**Por qué.** Un dominio vencido es una caída clásica y silenciosa, pero cambia una vez por año: no merece lugar fijo en
la pantalla.

**Descartado.** Correrlo a una hora fija: Gatus solo admite "cada X" desde que arranca, y un temporizador aparte serían
más piezas para algo que cambia una vez por año.

## Lo que no va al repo

**Decisión.** La IP del VPS y la dirección y el dominio de Bricka viven en `/etc/gatus/gatus.env`, en la HP. El
servidor de despliegue va en `local.mk`, ignorado por git. El README explica cómo replicar el sistema, sin mis datos.

**Por qué.** El VPS está detrás de Cloudflare justamente para no exponer su IP, y Bricka es de un cliente.

## Avisos y healthchecks.io

**Decisión.** Los avisos quedan en espera hasta que bottero, mi bot de WhatsApp, esté listo. healthchecks.io no entra
en este proyecto.

## Despliegue

**Decisión.** Compilar en la Yoga y desplegar con `make desplegar`, que prueba, compila, copia, instala y reinicia.

**Por qué.** Son siempre los mismos pasos, y hacerlos a mano es donde aparecen los olvidos.

## Pendiente

- **Datos de cada sistema (Beszel).** Falta decidir la dirección de la conexión entre el VPS y la HP; cualquiera de las
  dos rompe una dirección del aislamiento. Bricka queda afuera hasta definir cómo administro los servidores de clientes.
- **Endpoint de salud en Bricka**, para que el chequeo pruebe también la base de datos. Pedido en la planificación de
  Bricka.
- **Avisos por bottero**, cuando esté listo.

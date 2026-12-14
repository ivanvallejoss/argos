# Bitácora de Argos

Lo que se hizo y lo que apareció en el camino, por fecha.

## 18/11/2026 · Una tablet vieja de gama baja como panel

**Qué pasó.** Tenía guardada una Lenovo Tab M7 (TB-7305F): 1 GB de RAM, Android 9 Go, pantalla de 7" a 1024×600 y un
procesador de cuatro núcleos Cortex-A7 a 1,3 GHz. Apagada cargaba, pero prendida perdía el cargador a los segundos.
Antes de dar con la causa descarté un cargador débil, las apps instaladas (probé en modo seguro), un corte por
temperatura y un corto en el contacto ID del puerto. Era el cable microUSB: con uno nuevo cargó estable, de 6% a 40% en
unas dos horas.

**Qué hice.** Con la tablet andando, la pregunta pasó a ser para qué usarla. Android 9 ya no recibe actualizaciones de
seguridad y Chrome quedó congelado en la versión 138; Firefox (Fennec) todavía funciona en Android 8 o superior con ARM
de 32 bits. Evalué instalarle una imagen genérica de Android (GSI) y la descarté: mucho riesgo para poco beneficio.

Un equipo así no lo quiero cerca de nada importante, pero para mirar alcanza. Quedó como pantalla fija de monitoreo: le
dejé SSH por Termux para administrarla, la sumé a mi tailnet con su propia etiqueta y con la VPN siempre activa, y su
único acceso es el puerto del panel en la notebook. Nunca toca producción.

**Qué me quedó.** Un equipo viejo y sin actualizaciones todavía sirve si lo trato como no confiable: una sola tarea y un
solo puerto.

## 18/11/2026 · Instalación en la HP: dos avisos que no eran lo que parecían

**Qué pasó.** Compilé Gatus y argos en la Yoga, copié los binarios a la HP y los instalé como servicios de systemd. Al
verificar las unidades con `systemd-analyze verify` aparecieron dos avisos: "Support for option CPUAccounting= has been
removed and it is ignored". No eran de mis unidades, sino de `xfs_scrub_all.service` y `system-xfs_scrub.slice`, dos
unidades que trae el paquete de XFS de Ubuntu. `verify` también revisa las unidades de las que dependen las tuyas, y el
systemd de Ubuntu 26.04 ya no admite esa opción. Las mías pasaron: cuando una unidad está bien, `verify` no imprime
nada.

Al arrancar los servicios, argos anotó "no se pudo leer Gatus… connection refused" y, 30 segundos después, "Gatus
responde de nuevo". Los dos arrancaron en el mismo segundo. Que la unidad de argos diga que arranca después de Gatus
solo ordena el arranque: systemd da a Gatus por iniciado apenas lanza el proceso, antes de que abra su puerto.

**Qué hice.** Nada con los avisos de XFS. Con el arranque tampoco: argos reintenta solo cada 30 segundos. Más adelante,
cuando sumé la disponibilidad de 7 días, sí hizo falta que esa lectura esperara a la primera respuesta buena de Gatus,
porque si no, después de cada reinicio las tarjetas quedaban sin el porcentaje durante 5 minutos.

Los dos servicios arrancaron livianos: Gatus con unos 10 MB de memoria y argos con 3 MB, en una máquina con 3,3 GiB
útiles.

**Qué me quedó.** Un aviso en la salida no siempre habla de lo que estoy instalando: primero hay que leer de qué unidad
viene. Y que un servicio arranque después de otro no quiere decir que el otro ya esté listo.

## 18/11/2026 · Cómo se chequea cada sistema: un pedido HTTPS no es un ping

**Qué pasó.** Desde la HP, Gatus revisa cada sistema una vez por minuto, pero no todos de la misma forma.
ivanvallejos.dev y Bricka se chequean con un pedido HTTPS, igual que el que hace un navegador: pasa por el DNS, por
Cloudflare, llega al servidor y la app tiene que contestar 200 dentro de un tiempo máximo. A Bricka le di más margen
(5 segundos contra 3) porque su servidor está en Falkenstein, y el pedido va a `/backoffice`, que es donde responde la
app.

El VPS, en cambio, se chequea con un ping directo a su IP pública, sin pasar por Cloudflare. Para eso tuve que tocar su
firewall en Hetzner: solo dejaba entrar a 80 y 443 desde Cloudflare y tenía el SSH cerrado, así que desde casa no
llegaba nada. Agregué una regla que acepta ping solo desde la IP de mi casa.

**Qué hice.** Separé las dos preguntas. El pedido HTTPS responde "¿el sitio funciona?"; el ping responde "¿la máquina
está?". Con el ping aparte, si el sitio falla pero el VPS responde, sé que el problema está en el servicio y no en la
máquina. Sin la regla, el estado del VPS lo tendría que deducir de los errores de Cloudflare, y un nginx detenido se
vería igual que un servidor apagado.

La IP del VPS y la dirección de Bricka no están en el repo: viven en un archivo de entorno en la HP. El VPS está detrás
de Cloudflare para no exponer su IP, y Bricka es de un cliente.

**Qué me quedó.** Un ping dice si la máquina está; un pedido HTTPS dice si el servicio responde. Para saber dónde está
el problema necesito los dos. Y todavía falta una tercera pregunta, "¿la base de datos responde?", que queda pendiente
en Bricka con un endpoint de salud.

## 18/11/2026 · La regla que no estaba: la política de Tailscale sin guardar

**Qué pasó.** La tablet estaba en mi tailnet con la etiqueta `tag:panel` y sin acceso a nada; la política ya tenía una
prueba que le negaba el SSH a todos los equipos. Para que llegara al panel agregué una sola regla: `tag:panel` puede ir
al puerto 443 de `tag:homelab`, y nada más. Abrí la dirección del panel en la tablet y no cargó. El problema no estaba
en la tablet ni en el DNS: había escrito la regla y la prueba, pero no había apretado guardar. Guardé y el panel
apareció.

**Qué hice.** Junto con la regla escribí su prueba: la tablet tiene que poder entrar al 443 de la HP y no tiene que
poder entrar al SSH de la HP, a los puertos internos de Gatus y argos, ni al VPS. Tailscale corre esas pruebas cada vez
que se guarda la política, y si alguna falla, rechaza el cambio. Si algún día abro de más por error, me entero al
guardar y no cuando ya está aplicado.

Después lo comprobé desde la tablet, con Termux y por IP, porque Termux no resuelve los nombres de Tailscale. El SSH a
la HP y al VPS se cortó por tiempo: la política descarta esos paquetes. El pedido al panel por IP, en cambio, devolvió
un error raro, `000`, y no era un bloqueo. `tailscale serve` necesita que el navegador le diga el nombre del sitio en el
saludo TLS para saber qué certificado presentar, y al conectarse a una IP ese nombre no viaja. Con `curl --resolve`, que
se conecta a la IP pero manda el nombre, respondió 200.

**Qué me quedó.** Una regla que no guardé no existe. Las pruebas de la política son la red de seguridad: dicen qué tiene
que estar abierto y qué cerrado, y Tailscale no me deja guardar algo que las rompa. Y cuando algo se sirve por HTTPS
con un certificado para un nombre, para probarlo por IP hay que mandar igual el nombre.

## 18/11/2026 · Cuánto cuesta animar en una tablet de 1 GB

**Qué pasó.** La tablet vive enchufada, con la pantalla siempre prendida, y en Chaco la temperatura suele ser alta. Una
batería que pasa el día cargada y con calor envejece rápido, así que antes de decidir cuánto movimiento llevaba la
página quise saber cuánto le costaba a esta tablet. Su GPU es una Mali-400, y para ese chip Firefox dibuja por
software: cada cuadro de una animación lo calcula el procesador.

**Qué hice.** Medí dos corridas de 25 minutos en las mismas condiciones: enchufada, batería al 100%, mismo brillo y sin
tocarla. Una con la página animada sin parar y otra con la página quieta, anotando cada minuto temperatura y corriente
de la batería con `termux-battery-status`.

- Con animación, la temperatura subió de 27 a 29 °C y se quedó ahí. La corrida quieta arrancó justo después, con la
  tablet en 29 °C, y bajó a 27.
- La mediana de la corriente fue un 14% más baja con la página quieta, y sin los picos que aparecían con animación. El
  número absoluto no dice mucho, porque la unidad cambia según el fabricante; sirve para comparar en la misma tablet.

Después dejé el panel dos horas tal como funciona normalmente, abierto como app y sin que nadie lo toque: 27 °C
constantes y la batería en 100% todo el tiempo.

Con eso quedó la regla: las transiciones cortas cuando cambia un estado se quedan siempre, porque son las que avisan de
una caída; la única animación constante corre solo durante 2,5 minutos después de un toque. Como el panel casi nunca se
toca, en la práctica está quieto.

**Qué me quedó.** En hardware chico, medir antes de decidir: dos grados de diferencia parecen poco, pero en Chaco se
suman a una temperatura de base que ya es alta. Me queda repetir el registro un día de calor fuerte.

## 18/11/2026 · La tormenta hizo la prueba de reinicio por mí

**Qué pasó.** Esa tarde hubo una tormenta en mi ciudad y se cortaron la luz e internet. La HP no tiene batería, así que
se apagó. Cuando volvió la luz arrancó sola, y con ella Gatus y argos, que están habilitados en systemd; `tailscale
serve` volvió con su configuración guardada. En la tablet vi el aviso del corte de internet y, cuando volvió la
conexión, el panel se recuperó solo.

**Qué hice.** Nada, y ahí está lo interesante. Cuando después planifiqué la prueba de reiniciar la HP para comprobar que
el panel volviera solo, me di cuenta de que la tormenta ya la había hecho, y sin que yo preparara nada. Igual reinicié
a propósito con `sudo reboot` y volvió todo, sin tocar la tablet.

**Qué me quedó.** La prueba más honesta es la que no se planea. Y una máquina sin batería depende de que todo arranque
solo: si algún servicio necesitara que yo lo levantara a mano, el primer corte de luz lo dejaría caído.

## 19/11/2026 · Por qué el despliegue pasa por /tmp

**Qué pasó.** Para instalar en la HP copio los archivos a `/tmp/argos` y desde ahí los instalo en su lugar definitivo:
los binarios en `/usr/local/bin`, la configuración en `/etc/gatus` y las unidades en `/etc/systemd/system`.

**Qué hice.** Usé `/tmp` como zona de paso. Copio con mi usuario, que no puede escribir en esas carpetas del sistema,
pero sí en `/tmp`. Después `install`, con `sudo`, deja cada archivo en su lugar con el dueño y los permisos correctos en
un solo paso. Lo que queda en `/tmp` no lo necesita nadie, y como `/tmp` se vacía en cada arranque, no se acumulan
copias viejas.

Que se vacíe tiene una consecuencia: después de un reinicio, `/tmp/argos` ya no existe y hay que crearla de nuevo. Por
eso el Makefile la crea cada vez que despliega.

**Qué me quedó.** Separar "copiar" de "instalar": la copia va a un lugar descartable y la instalación la hace una sola
herramienta que fija dueño y permisos.

## 14/12/2026 · El diseño nuevo contra lo que argos ya sabía

**Qué pasó.** Las tarjetas apilaban de forma desordenada cada sistema nuevo, así que diseñé el panel de nuevo: una fila
por sistema. Al llevarlo al código, el diseño chocaba con argos en cuatro puntos. No tenía el estado "con fallas". Su
historial pedía dos horas, más de las mediciones que guarda Gatus. Mostraba la disponibilidad de 30 días en vez de 7. Y
armaba el resumen en la página, con lo que se perdían los avisos de dominios, de la notebook que no mide y del corte de
internet.

**Qué hice.** Cerré esas cuatro decisiones antes de tocar el código (están en `decisiones.md`). Antes de publicarlo, el
panel se probó con argos de verdad contra un Gatus falso, en nueve escenarios y a 1024×600. El cambio quedó
desactualizado porque en el medio entró el pipeline: se rehízo sobre el commit nuevo y pasó los verbos del pipeline y su
prueba de humo. Lo publicó el pipeline y se vio bien en la tablet.

**Qué me quedó.** Un diseño hecho aparte trae supuestos sobre los datos que el sistema no siempre cumple: conviene
compararlo con lo que el sistema ya decidió antes de escribir código.

## 14/12/2026 · La tablet se quedó sin SSH y sin Tailscale

**Qué pasó.** No podía entrar a la tablet por SSH y tampoco estaba en la tailnet. No sé por qué se cayeron. Lo más
probable es que Android haya cerrado Termux y Tailscale para liberar memoria, pero no está confirmado. Con Termux
cerrado, `sshd` se va con él y no vuelve solo.

**Qué hice.** Abrí Termux en la tablet, levanté `sshd` y entré desde la computadora por la red de casa. Instalé
termux-services y dejé `sshd` como servicio (`sv-enable sshd`): si se cae, se vuelve a levantar, y si Android cierra
Termux, alcanza con abrirlo para que arranque solo. Tailscale lo reconecté sin tocar la tablet, desde esa misma sesión,
con el intent que expone la app:

    am broadcast -n com.tailscale.ipn/.IPNReceiver -a com.tailscale.ipn.CONNECT_VPN

Después el panel volvió a cargar. Para que no se repita, activé `termux-wake-lock`, saqué a [Termux y Tailscale] de la
optimización de batería y [revisé que la VPN siguiera como siempre activa / reactivé la VPN siempre activa, que se había
desactivado]. Termux:Boot, para que `sshd` vuelva también después de un reinicio, [queda pendiente / no lo instalé].

**Qué me quedó.** En una tablet de 1 GB, que algo siga corriendo en segundo plano lo decide Android, no yo. Lo que sí
puedo hacer es que vuelva solo, o con un solo toque.

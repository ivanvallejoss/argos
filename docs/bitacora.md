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

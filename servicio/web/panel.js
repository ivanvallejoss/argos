'use strict';

// Argos: pide el estado a la notebook y pinta el panel. Sin dependencias.
// La tablet dibuja por software: solo se toca el DOM cuando algo cambió.

(() => {
  const CADA_MS = 30000; // cada cuánto pide el estado
  const ESPERA_MAX_MS = 10000; // corte de un pedido que no vuelve
  const FALLAS_PARA_SIN_CONEXION = 2; // pedidos fallidos seguidos para decir "sin conexión"
  const BARRAS = 30; // historial: una barra por chequeo, la última media hora
  const DIA_DESDE = 7; // tema claro de 7 a 20 h, según el reloj de la tablet
  const DIA_HASTA = 20;
  const CORRIMIENTO_MS = 10 * 60 * 1000; // anti-retención: mueve el panel hasta 4 px

  const ETIQUETA = { ok: 'arriba', fallando: 'con fallas', caido: 'caído', sin_dato: 'sin datos' };
  const CLASE_TONO = { caido: 'bad', fallando: 'warn', tenue: 'meh', secundario: 'sub' };

  const raiz = document.documentElement;
  const $ = (id) => document.getElementById(id);
  const panel = document.querySelector('.panel');
  const resumen = $('resumen');
  const internet = $('internet');
  const textoInternet = internet.querySelector('.txt');
  const reloj = $('reloj');
  const contenedor = $('filas');

  let version = null;
  let fallas = 0;
  let temporizador = 0;
  let temporizadorReloj = 0;
  let ultimoExito = null;
  let firmaFilas = '';
  let firmaResumen = '';
  const filas = new Map();

  // Solo toca el DOM si algo cambió: menos trabajo de dibujado.
  function poner(el, texto) {
    if (el.textContent !== texto) el.textContent = texto;
  }

  function ponerEstado(el, estado) {
    if (el.dataset.state !== estado) el.dataset.state = estado;
  }

  function nodo(etiqueta, clase, texto = '') {
    const el = document.createElement(etiqueta);
    if (clase) el.className = clase;
    el.textContent = texto;
    return el;
  }

  function dosCifras(n) {
    return (n < 10 ? '0' : '') + n;
  }

  function hora(fecha) {
    return `${dosCifras(fecha.getHours())}:${dosCifras(fecha.getMinutes())}`;
  }

  // "12 s", "4 min", "2 h"
  function duracion(segundos) {
    if (segundos < 60) return `${segundos} s`;
    const minutos = Math.floor(segundos / 60);
    if (minutos < 60) return `${minutos} min`;
    return `${Math.floor(minutos / 60)} h`;
  }

  function porcentaje(v) {
    return `${v.toLocaleString('es-AR', { minimumFractionDigits: 2, maximumFractionDigits: 2 })} %`;
  }

  // Lo que sigue a la etiqueta del estado: desde cuándo falla o, sin dato, el motivo.
  function nota(s) {
    if (s.estado === 'ok') return '';
    if (s.desde_s >= 0) return ` · hace ${s.desde_mas ? 'más de ' : ''}${duracion(s.desde_s)}`;
    return s.detalle ? ` · ${s.detalle}` : '';
  }

  // --- Resumen del encabezado: lo redacta argos, la página solo lo pinta -------

  function pintarResumen(partes) {
    const firma = JSON.stringify(partes);
    if (firma === firmaResumen) return;
    firmaResumen = firma;
    const fragmento = document.createDocumentFragment();
    partes.forEach((p, i) => {
      if (i > 0) fragmento.appendChild(nodo('span', 'sep', ' · '));
      fragmento.appendChild(nodo('span', CLASE_TONO[p.tono] || '', p.texto));
    });
    resumen.replaceChildren(fragmento);
  }

  // --- Filas ------------------------------------------------------------------

  function crearFila(nombre) {
    const f = {
      raiz: nodo('div', 'row'),
      estado: nodo('div', 'state'),
      etiqueta: nodo('span', ''),
      historial: nodo('div', 'hist'),
      latencia: nodo('div', 'num lat'),
      uptime: nodo('div', 'num upt'),
      chequeo: nodo('div', 'num last'),
      ultimoEstado: null,
    };
    f.estado.append(nodo('span', 'dot'), f.etiqueta);
    const sistema = document.createElement('div');
    sistema.append(nodo('div', 'name', nombre), f.estado);
    for (let i = 0; i < BARRAS; i++) f.historial.appendChild(document.createElement('i'));
    f.raiz.append(sistema, f.historial, f.latencia, f.uptime, f.chequeo);
    f.estado.addEventListener('animationend', () => f.estado.classList.remove('avisando'));
    return f;
  }

  // Rearma las filas solo si cambió la lista de sistemas.
  function rearmar(sistemas) {
    const nuevas = new Map();
    const fragmento = document.createDocumentFragment();
    for (const s of sistemas) {
      const f = filas.get(s.nombre) || crearFila(s.nombre);
      nuevas.set(s.nombre, f);
      fragmento.appendChild(f.raiz);
    }
    contenedor.replaceChildren(fragmento);
    filas.clear();
    nuevas.forEach((f, nombre) => filas.set(nombre, f));
  }

  // Barras: '' funcionó, 'd' falló, 'n' sin medición (relleno a la izquierda).
  function pintarHistorial(contenedorHistorial, lista) {
    const barras = contenedorHistorial.children;
    const desde = BARRAS - lista.length; // las más nuevas quedan a la derecha
    for (let i = 0; i < BARRAS; i++) {
      const j = i - desde;
      const clase = j < 0 ? 'n' : lista[j] ? '' : 'd';
      if (barras[i].className !== clase) barras[i].className = clase;
    }
  }

  function pintarFila(f, s) {
    // Aviso por cambio de estado: siempre activo, haya o no alguien mirando.
    if (f.ultimoEstado !== null && f.ultimoEstado !== s.estado && s.estado === 'caido') {
      f.estado.classList.add('avisando');
    }
    f.ultimoEstado = s.estado;
    ponerEstado(f.raiz, s.estado);
    poner(f.etiqueta, (ETIQUETA[s.estado] || s.estado) + nota(s));
    f.historial.hidden = s.historial.length === 0; // la notebook no tiene historial propio
    pintarHistorial(f.historial, s.historial.slice(-BARRAS));
    let latencia = '—';
    if (s.estado === 'ok' && s.latencia_ms >= 0) latencia = s.latencia_ms === 0 ? '<1 ms' : `${s.latencia_ms} ms`;
    poner(f.latencia, latencia);
    poner(f.uptime, typeof s.disponibilidad_30d === 'number' ? porcentaje(s.disponibilidad_30d) : '—');
    poner(f.chequeo, s.hace_s >= 0 ? `hace ${duracion(s.hace_s)}` : '—');
  }

  function pintar(datos) {
    raiz.classList.remove('desconectado');
    if (datos.general.estado === 'caido') raiz.setAttribute('data-alert', '');
    else raiz.removeAttribute('data-alert');
    pintarResumen(datos.general.partes);
    ponerEstado(internet, datos.internet);
    poner(textoInternet, datos.internet === 'caido' ? 'Sin internet' : 'Internet');

    const firma = datos.sistemas.map((s) => s.nombre).join('\n');
    if (firma !== firmaFilas) {
      rearmar(datos.sistemas);
      firmaFilas = firma;
    }
    for (const s of datos.sistemas) pintarFila(filas.get(s.nombre), s);
    ultimoExito = new Date();
  }

  // Lo decide la página: si la notebook no responde, nadie más puede avisarlo.
  function pintarSinConexion() {
    raiz.classList.add('desconectado');
    raiz.removeAttribute('data-alert');
    ponerEstado(internet, 'sin_dato');
    poner(textoInternet, 'Internet');
    pintarResumen([
      { texto: 'Sin conexión con la notebook' },
      { texto: ultimoExito ? `último dato ${hora(ultimoExito)}` : 'todavía sin datos', tono: 'secundario' },
    ]);
  }

  async function actualizar() {
    clearTimeout(temporizador);
    const control = new AbortController();
    const corte = setTimeout(() => control.abort(), ESPERA_MAX_MS);
    try {
      const resp = await fetch('/api/estado', { cache: 'no-store', signal: control.signal });
      if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
      const datos = await resp.json();
      // Versión nueva desplegada en la notebook: recargar sin tocar la tablet.
      if (version === null) version = datos.version;
      else if (datos.version !== version) {
        location.reload();
        return;
      }
      fallas = 0;
      pintar(datos);
    } catch (_) {
      fallas += 1;
      if (fallas >= FALLAS_PARA_SIN_CONEXION || ultimoExito === null) pintarSinConexion();
    } finally {
      clearTimeout(corte);
      if (!document.hidden) temporizador = setTimeout(actualizar, CADA_MS);
    }
  }

  // --- Reloj y tema: una vez por minuto, al cambiar el minuto -----------------

  function tic() {
    clearTimeout(temporizadorReloj);
    const ahora = new Date();
    poner(reloj, hora(ahora));
    const h = ahora.getHours();
    const tema = h >= DIA_DESDE && h < DIA_HASTA ? 'day' : 'night';
    if (raiz.dataset.theme !== tema) raiz.dataset.theme = tema;
    temporizadorReloj = setTimeout(tic, 60000 - ahora.getSeconds() * 1000 - ahora.getMilliseconds() + 50);
  }

  // --- Anti-retención: corrimientos de hasta 4 px, sin transición -------------

  const CORRIMIENTOS = [[0, 0], [4, 0], [4, 4], [0, 4], [-4, 4], [-4, 0], [-4, -4], [0, -4], [4, -4]];
  let corrimiento = 0;

  function correr() {
    corrimiento = (corrimiento + 1) % CORRIMIENTOS.length;
    const [x, y] = CORRIMIENTOS[corrimiento];
    panel.style.transform = `translate(${x + 4}px, ${y}px)`;
  }

  // Con la pantalla apagada o la app en segundo plano no se pide nada.
  document.addEventListener('visibilitychange', () => {
    if (document.hidden) {
      clearTimeout(temporizador);
      clearTimeout(temporizadorReloj);
    } else {
      tic();
      actualizar();
    }
  });

  // Guarda la página para poder mostrar "sin conexión" aunque se recargue
  // con la notebook caída.
  if ('serviceWorker' in navigator) {
    navigator.serviceWorker.register('/sw.js').catch(() => {});
  }

  tic();
  setInterval(correr, CORRIMIENTO_MS);
  actualizar();
})();

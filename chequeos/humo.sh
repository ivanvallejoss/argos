#!/usr/bin/env bash
# Smoke test de Argos. Corre en el runner después del deploy y pide la página igual que la
# pantalla: por la tailnet, al 443 que publica `tailscale serve`. Revisa que:
#
#   1. cada archivo de la página sea igual al de servicio/web/ de este commit;
#   2. en /api/estado, la Notebook diga que Gatus está al día, y las tarjetas sean exactamente
#      los sistemas de gatus/config.yaml más la Notebook. Después de reiniciar Gatus tardan las
#      primeras mediciones y la siguiente lectura de argos: espera hasta ESPERA_ESTADO segundos.
#
# No revisa que los sistemas estén bien: un sistema caído cuando se publica no es una falla del
# deploy.
#
# Se conecta a DEPLOY_HOST (IP de Tailscale del servidor) pero manda el nombre PANEL_HOST:
# `tailscale serve` elige el certificado por el nombre que llega en el saludo TLS.
#
# El log del runner puede ser público: solo dice qué pasó y, si falla, qué archivo o qué nombre
# no coincide. Nunca imprime la respuesta de argos.
#
# Necesita curl, jq, yq y sha256sum (vienen en el runner de GitHub).

set -euo pipefail

: "${PANEL_HOST:?smoke: falta PANEL_HOST (nombre del servidor en la tailnet)}"
: "${DEPLOY_HOST:?smoke: falta DEPLOY_HOST (IP de Tailscale del servidor)}"
ESPERA_ESTADO="${ESPERA_ESTADO:-120}"

for herramienta in curl jq yq sha256sum; do
  command -v "$herramienta" >/dev/null || { echo "smoke: falta $herramienta"; exit 1; }
done

base="https://$PANEL_HOST"
# Siempre directo por la tailnet, aunque el entorno tenga un proxy configurado.
pedir() { curl -fsS --max-time 15 --noproxy '*' --resolve "$PANEL_HOST:443:$DEPLOY_HOST" "$base$1"; }

# --- 1. La página ----------------------------------------------------------------------------

iguales=0 distintos=0
while IFS= read -r -d '' archivo; do
  ruta="${archivo#servicio/web/}"
  if [[ "$ruta" == index.html ]]; then url=/; else url="/$ruta"; fi
  esperado="$(sha256sum <"$archivo" | cut -d' ' -f1)"
  if ! servido="$(pedir "$url" | sha256sum | cut -d' ' -f1)"; then
    echo "smoke: no pude pedir $url"
    distintos=$((distintos + 1))
  elif [[ "$servido" != "$esperado" ]]; then
    echo "smoke: $ruta no es el de este commit"
    distintos=$((distintos + 1))
  else
    iguales=$((iguales + 1))
  fi
done < <(find servicio/web -type f -print0 | sort -z)

if ((distintos > 0)); then
  echo "smoke: la página no es la de este commit ($distintos de $((iguales + distintos)) archivos)"
  exit 1
fi
echo "smoke: página igual a la del commit ($iguales archivos)"

# --- 2. El estado ----------------------------------------------------------------------------

esperados="$( { yq -r '.endpoints[] | select(.group == "sistemas") | .name' gatus/config.yaml; echo Notebook; } | sort -u)"

limite=$((SECONDS + ESPERA_ESTADO))
while :; do
  motivo=""
  if ! estado="$(pedir /api/estado)"; then
    motivo="argos no responde /api/estado"
  elif ! jq -e '[.sistemas[] | select(.nombre == "Notebook" and .estado == "ok")] | length == 1' >/dev/null <<<"$estado"; then
    motivo="la Notebook no dice que Gatus esté al día"
  else
    tarjetas="$(jq -r '.sistemas[].nombre' <<<"$estado" | sort -u)"
    [[ "$tarjetas" == "$esperados" ]] || motivo="las tarjetas no son los sistemas de config.yaml"
  fi
  [[ -z "$motivo" ]] && break
  if ((SECONDS >= limite)); then
    echo "smoke: $motivo (esperé ${ESPERA_ESTADO} s)"
    if [[ "$motivo" == "las tarjetas"* ]]; then
      faltan="$(comm -23 <(echo "$esperados") <(echo "$tarjetas") | paste -sd, -)"
      sobran="$(comm -13 <(echo "$esperados") <(echo "$tarjetas") | paste -sd, -)"
      [[ -n "$faltan" ]] && echo "smoke:   faltan: $faltan"
      [[ -n "$sobran" ]] && echo "smoke:   sobran: $sobran"
    fi
    exit 1
  fi
  sleep 5
done

echo "smoke: Gatus al día y $(($(wc -l <<<"$esperados") - 1)) sistemas, los de config.yaml"

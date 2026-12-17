#!/usr/bin/env bash
# Compila NetRunner per Linux in dist/linux/ e apre la cartella.
# Le varianti sono compilate in parallelo:
#   dist/linux/netrunner         da terminale, senza dipendenze in più
#   dist/linux/netrunner-tray    icona nell'area di notifica (-tags tray, senza cgo);
#                         se l'area di notifica manca, si comporta come l'altra
#   dist/linux/netrunner-desktop finestra desktop HUD (-tags desktop). Serve cgo:
#                         un compilatore C e le librerie di sviluppo X11/OpenGL,
#                         es. su Debian/Ubuntu:
#                         sudo apt install gcc libgl1-mesa-dev xorg-dev libasound2-dev
#                         Si compila solo per l'architettura di questo PC.
#
# Uso (da qualunque cartella):
#   scripts/build-linux.sh                 # tutte, architettura di questo PC
#   scripts/build-linux.sh console|tray|desktop  # una sola variante
#   scripts/build-linux.sh both            # console + tray
#   scripts/build-linux.sh arm64           # amd64 | arm64 | 386 | arm
#   scripts/build-linux.sh --test          # esegue prima i test
#   scripts/build-linux.sh --no-open       # non apre il file manager
#
# Accanto agli eseguibili copia netrunner.png, utile per un lanciatore .desktop.
set -euo pipefail

cd "$(dirname "$0")/.."

arch="" variant=all test=0 open=1
for a in "$@"; do
  case "$a" in
    amd64|arm64|386|arm) arch="$a" ;;
    all|both|console|tray|desktop) variant="$a" ;;
    --test) test=1 ;;
    --no-open) open=0 ;;
    -h|--help) sed -n '2,21p' "$0"; exit 0 ;;
    *) echo "Argomento sconosciuto: $a (vedi --help)" >&2; exit 2 ;;
  esac
done

command -v go >/dev/null || { echo "Go non trovato nel PATH: installalo da https://go.dev/dl/" >&2; exit 1; }
[ -n "$arch" ] || arch="$(go env GOARCH)"

# La finestra desktop usa cgo: serve un compilatore C e niente
# compilazione incrociata. Con "all" la si salta avvisando, con "desktop" è un errore.
desktop=0
case "$variant" in all|desktop) desktop=1 ;; esac
if [ "$desktop" = 1 ]; then
  why=""
  if [ "$(go env GOHOSTOS)" != linux ]; then
    why="si compila solo su Linux"
  elif [ "$arch" != "$(go env GOHOSTARCH)" ]; then
    why="si compila solo per l'architettura di questo PC ($(go env GOHOSTARCH))"
  elif ! command -v "$(go env CC)" >/dev/null 2>&1; then
    why="serve un compilatore C ($(go env CC)) e le librerie X11/OpenGL (vedi --help)"
  fi
  if [ -n "$why" ]; then
    echo "Attenzione: salto la versione desktop: $why." >&2
    [ "$variant" = desktop ] && exit 1
    desktop=0
  fi
fi

if [ "$test" = 1 ]; then
  echo "Test in corso..."
  go test ./...
fi

mkdir -p dist/linux
tmp="$(mktemp -d dist/linux/.build.XXXXXX)"
trap 'rm -rf "$tmp"' EXIT

# --- compilazioni in parallelo ---
pids=() names=() logs=()
build() { # nome, tags, cgo
  local out="dist/linux/$1"
  rm -f "$out" # go build non sovrascrive file che non riconosce
  CGO_ENABLED="${3:-0}" GOOS=linux GOARCH="$arch" go build -trimpath ${2:+-tags "$2"} -ldflags "-s -w" -o "$out" . >"$tmp/$1.log" 2>&1 &
  pids+=($!) names+=("$1") logs+=("$tmp/$1.log")
}
case "$variant" in all|both|console) build netrunner "" ;; esac
case "$variant" in all|both|tray) build netrunner-tray tray ;; esac
[ "$desktop" = 1 ] && build netrunner-desktop desktop 1
echo "Compilo ${#pids[@]} variante/i in parallelo (linux/$arch)..."

# Le varianti sono indipendenti: se una fallisce le altre restano.
failed=0 done_s="" fail_s=""
for i in "${!pids[@]}"; do
  if wait "${pids[$i]}"; then
    echo "Fatto: $PWD/dist/linux/${names[$i]} ($(du -h "dist/linux/${names[$i]}" | awk '{print $1}'))"
    done_s="$done_s ${names[$i]}"
  else
    fail_s="$fail_s ${names[$i]}"
    echo "Compilazione di ${names[$i]} fallita:" >&2
    cat "${logs[$i]}" >&2
    [ "${names[$i]}" = netrunner-desktop ] && echo "(Per la versione desktop servono le librerie di sviluppo X11/OpenGL: vedi --help.)" >&2
    failed=1
  fi
done
cp assets/netrunner.png dist/linux/netrunner.png
if [ "$failed" = 1 ]; then
  echo "Riuscite:${done_s:- nessuna} — Fallite:$fail_s" >&2
fi

# Apre la cartella solo se c'è una sessione grafica.
if [ "$open" = 1 ] && [ -n "${DISPLAY:-}${WAYLAND_DISPLAY:-}" ] && command -v xdg-open >/dev/null; then
  xdg-open dist/linux >/dev/null 2>&1 &
fi
exit "$failed"

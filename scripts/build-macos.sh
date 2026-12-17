#!/usr/bin/env bash
# Compila NetRunner per macOS in dist/macos/ e lo mostra nel Finder.
# Le varianti sono compilate in parallelo:
#   dist/macos/netrunner         da terminale, senza dipendenze in più
#   dist/macos/NetRunner.app     icona nella barra dei menu, niente terminale né Dock
#                         (-tags tray; serve cgo, cioè gli strumenti di Xcode:
#                         xcode-select --install)
#   dist/macos/NetRunnerHUD.app  finestra desktop HUD (-tags desktop, senza cgo)
#
# Uso (da qualunque cartella):
#   scripts/build-macos.sh                 # tutte, architettura di questo Mac
#   scripts/build-macos.sh console|tray|desktop  # una sola variante
#   scripts/build-macos.sh both            # console + tray
#   scripts/build-macos.sh arm64|amd64     # architettura
#   scripts/build-macos.sh universal       # binari universali (arm64 + amd64, con lipo)
#   scripts/build-macos.sh --test          # esegue prima i test
#   scripts/build-macos.sh --no-open       # non apre il Finder
set -euo pipefail

cd "$(dirname "$0")/.."

arch="" variant=all test=0 open=1
for a in "$@"; do
  case "$a" in
    arm64|amd64|universal) arch="$a" ;;
    all|both|console|tray|desktop) variant="$a" ;;
    --test) test=1 ;;
    --no-open) open=0 ;;
    -h|--help) sed -n '2,17p' "$0"; exit 0 ;;
    *) echo "Argomento sconosciuto: $a (vedi --help)" >&2; exit 2 ;;
  esac
done

command -v go >/dev/null || { echo "Go non trovato nel PATH: installalo da https://go.dev/dl/" >&2; exit 1; }
[ -n "$arch" ] || arch="$(go env GOARCH)"
archs=("$arch")
[ "$arch" = universal ] && archs=(arm64 amd64)

console=0 tray=0 desktop=0
case "$variant" in
  all) console=1 tray=1 desktop=1 ;;
  both) console=1 tray=1 ;;
  console) console=1 ;;
  tray) tray=1 ;;
  desktop) desktop=1 ;;
esac
if [ "$tray" = 1 ] && ! xcrun --find clang >/dev/null 2>&1; then
  echo "Attenzione: la versione con tray richiede gli strumenti di Xcode (xcode-select --install)." >&2
  [ "$console" = 1 ] || [ "$desktop" = 1 ] || exit 1
  echo "Salto la versione con tray." >&2
  tray=0
fi

if [ "$test" = 1 ]; then
  echo "Test in corso..."
  go test ./...
fi

mkdir -p dist/macos
tmp="$(mktemp -d dist/macos/.build.XXXXXX)"
trap 'rm -rf "$tmp"' EXIT

# --- compilazioni in parallelo ---
# Le varianti sono indipendenti: se una fallisce le altre vengono comunque
# prodotte, e lo script termina con errore.
pids=() names=() logs=() kinds=()
bg() { # variante (console|tray|desktop), nome, comando...
  local kind="$1" name="$2"; shift 2
  local log="$tmp/$(echo "$name" | tr -c 'a-zA-Z0-9\n' _).log"
  "$@" >"$log" 2>&1 &
  pids+=($!) names+=("$name") logs+=("$log") kinds+=("$kind")
}
build() { # goarch, output, tags, cgo
  CGO_ENABLED="$4" GOOS=darwin GOARCH="$1" go build -trimpath ${3:+-tags "$3"} -ldflags "-s -w" -o "$2" .
}
for a in "${archs[@]}"; do
  [ "$console" = 1 ] && bg console "netrunner ($a)" build "$a" "$tmp/console-$a" "" 0
  [ "$tray" = 1 ] && bg tray "NetRunner.app ($a)" build "$a" "$tmp/tray-$a" tray 1
  [ "$desktop" = 1 ] && bg desktop "NetRunnerHUD.app ($a)" build "$a" "$tmp/desktop-$a" desktop 0
done
echo "Compilo ${#pids[@]} binari in parallelo (darwin/$arch)..."

# Una variante è riuscita solo se lo sono tutte le sue architetture (universal).
ok_console=$console ok_tray=$tray ok_desktop=$desktop
failed=0
for i in "${!pids[@]}"; do
  if ! wait "${pids[$i]}"; then
    echo "Compilazione di ${names[$i]} fallita:" >&2
    cat "${logs[$i]}" >&2
    failed=1
    case "${kinds[$i]}" in
      console) ok_console=0 ;;
      tray) ok_tray=0 ;;
      desktop) ok_desktop=0 ;;
    esac
  fi
done

done_s="" fail_s=""
# discard: una variante fallita non deve lasciare il risultato di una
# compilazione precedente, che sembrerebbe appena compilato.
discard() { # percorso, nome
  if [ -e "$1" ]; then
    rm -rf "$1"
    echo "Rimosso $1 della compilazione precedente." >&2
  fi
  fail_s="$fail_s $2"
}

# combine: un solo binario si sposta, più architetture si uniscono con lipo.
combine() { # output, binari...
  local out="$1"; shift
  if [ $# -eq 1 ]; then mv "$1" "$out"; else lipo -create -output "$out" "$@"; fi
}

reveal=""
if [ "$ok_console" = 1 ]; then
  rm -f dist/macos/netrunner # go build non sovrascrive file che non riconosce (es. universali)
  combine dist/macos/netrunner "$tmp"/console-*
  echo "Fatto: $PWD/dist/macos/netrunner ($(du -h dist/macos/netrunner | awk '{print $1}'))"
  reveal="dist/macos/netrunner"
  done_s="$done_s netrunner"
elif [ "$console" = 1 ]; then
  discard dist/macos/netrunner netrunner
fi

# make_app crea un pacchetto .app con l'icona e una firma locale (ad hoc).
make_app() { # nome, prefisso dei binari, bundle id, LSUIElement (true/false)
  local app="dist/macos/$1.app"
  rm -rf "$app"
  mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
  combine "$app/Contents/MacOS/netrunner" "$tmp/$2"-*
  cp assets/netrunner.icns "$app/Contents/Resources/netrunner.icns"
  cat >"$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key><string>$1</string>
  <key>CFBundleDisplayName</key><string>$1</string>
  <key>CFBundleIdentifier</key><string>$3</string>
  <key>CFBundleExecutable</key><string>netrunner</string>
  <key>CFBundleIconFile</key><string>netrunner</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>1.0</string>
  <key>CFBundleVersion</key><string>1</string>
  <key>LSMinimumSystemVersion</key><string>12.0</string>
  <key>LSUIElement</key><$4/>
  <key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
PLIST
  # Firma locale (ad hoc): senza, macOS potrebbe rifiutare il pacchetto.
  codesign --force --sign - "$app" >/dev/null 2>&1 || echo "Attenzione: firma ad hoc di $1.app non riuscita." >&2
  echo "Fatto: $PWD/$app"
  reveal="$app"
  done_s="$done_s $1.app"
}

# Tray: LSUIElement, quindi nessuna icona nel Dock, solo quella nella barra dei menu.
if [ "$ok_tray" = 1 ]; then
  make_app NetRunner tray com.github.jacklocke.netrunner true
elif [ "$tray" = 1 ]; then
  discard dist/macos/NetRunner.app NetRunner.app
fi
# Desktop: è una finestra normale, con la sua icona nel Dock.
if [ "$ok_desktop" = 1 ]; then
  make_app NetRunnerHUD desktop com.github.jacklocke.netrunner.hud false
elif [ "$desktop" = 1 ]; then
  discard dist/macos/NetRunnerHUD.app NetRunnerHUD.app
fi

if [ "$failed" = 1 ]; then
  echo "Riuscite:${done_s:- nessuna} — Fallite:$fail_s" >&2
fi
if [ "$open" = 1 ] && [ -n "$reveal" ]; then
  open -R "$reveal"
fi
exit "$failed"

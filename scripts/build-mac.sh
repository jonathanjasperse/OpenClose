#!/usr/bin/env bash
# Builds OpenClose for macOS and packages it as a drag-to-Applications DMG:
#   dist/OpenClose-<version>-macOS-<arm64|x64>.dmg
#
# Bundles everything the app needs inside "OpenClose.app/Contents/Resources":
#   llama/    llama.cpp server (Metal on Apple Silicon)
#   dictation/ offline voice prompts (Whisper)
#   searxng/  private web search (portable Python + SearXNG)
#
# Usage:  scripts/build-mac.sh [arm64|x64]      (defaults to this Mac's CPU)
# Optional signing/notarization (set as GitHub secrets in the workflow):
#   MACOS_SIGN_IDENTITY   e.g. "Developer ID Application: Your Name (TEAMID)"
#   APPLE_ID, APPLE_TEAM_ID, APPLE_APP_PASSWORD   for notarization
set -euo pipefail

cd "$(dirname "$0")/.."
ROOT=$(pwd)
ARCH=${1:-$( [ "$(uname -m)" = "arm64" ] && echo arm64 || echo x64 )}
json() { python3 -c "import json,sys; d=json.load(open('$1')); print(eval('d'+sys.argv[1]))" "$2"; }

VERSION=$(json wails.json "['info']['productVersion']")
LLAMA=$(json scripts/deps.json "['llamaCpp']")
PYREL=$(json scripts/deps.json "['pythonStandalone']['release']")
PYVER=$(json scripts/deps.json "['pythonStandalone']['version']")
SXC=$(json scripts/deps.json "['searxngCommit']")

if [ "$ARCH" = "arm64" ]; then
  GOARCH=arm64; TRIPLE=aarch64-apple-darwin; LLAMA_ASSET="llama-$LLAMA-bin-macos-arm64.tar.gz"; OSX_ARCH=arm64
else
  GOARCH=amd64; TRIPLE=x86_64-apple-darwin; LLAMA=$(json scripts/deps.json "['llamaCppIntelMac']"); LLAMA_ASSET="llama-$LLAMA-bin-macos-x64.tar.gz"; OSX_ARCH=x86_64
fi
DEPS="$ROOT/build/deps/darwin-$GOARCH"
CACHE="$ROOT/build/.cache"
mkdir -p "$DEPS" "$CACHE" "$ROOT/dist"
echo "== OpenClose $VERSION — macOS $ARCH =="

fetch() { [ -f "$2" ] || { echo "  downloading $1"; curl -fsSL --retry 3 -o "$2.part" "$1" && mv "$2.part" "$2"; }; }

# ---------------------------------------------------------------- llama.cpp
if [ "$(cat "$DEPS/llama/.version" 2>/dev/null)" != "$LLAMA" ]; then
  echo "Preparing llama.cpp $LLAMA ..."
  fetch "https://github.com/ggml-org/llama.cpp/releases/download/$LLAMA/$LLAMA_ASSET" "$CACHE/$LLAMA_ASSET"
  rm -rf "$DEPS/llama" "$CACHE/llama-x" && mkdir -p "$DEPS/llama" "$CACHE/llama-x"
  tar -xzf "$CACHE/$LLAMA_ASSET" -C "$CACHE/llama-x"
  SRC=$(find "$CACHE/llama-x" -name llama-server -type f | head -1 | xargs dirname)
  cp -a "$SRC/llama-server" "$SRC"/*.dylib "$SRC"/LICENSE* "$DEPS/llama/" 2>/dev/null || true
  cp -a "$SRC"/*.metal "$DEPS/llama/" 2>/dev/null || true
  echo "$LLAMA" > "$DEPS/llama/.version"
fi

# ---------------------------------------------------------------- SearXNG
STAMP="py$PYVER+$PYREL/searxng-$SXC"
if [ "$(cat "$DEPS/searxng/.version" 2>/dev/null)" != "$STAMP" ]; then
  echo "Preparing private web search ..."
  rm -rf "$DEPS/searxng" && mkdir -p "$DEPS/searxng/app" "$DEPS/searxng/shim"
  PYTAR="cpython-$PYVER+$PYREL-$TRIPLE-install_only_stripped.tar.gz"
  fetch "https://github.com/astral-sh/python-build-standalone/releases/download/$PYREL/${PYTAR//+/%2B}" "$CACHE/$PYTAR"
  tar -xzf "$CACHE/$PYTAR" -C "$DEPS/searxng"          # -> searxng/python
  PY="$DEPS/searxng/python/bin/python3"
  fetch "https://github.com/searxng/searxng/archive/$SXC.zip" "$CACHE/searxng-$SXC.zip"
  rm -rf "$CACHE/sx-x" && mkdir -p "$CACHE/sx-x" && unzip -q "$CACHE/searxng-$SXC.zip" -d "$CACHE/sx-x"
  SXSRC=$(find "$CACHE/sx-x" -maxdepth 1 -mindepth 1 -type d | head -1)
  cp -R "$SXSRC/searx" "$SXSRC/requirements.txt" "$SXSRC/LICENSE" "$DEPS/searxng/app/"
  SHORT=${SXC:0:7}
  cat > "$DEPS/searxng/app/searx/version_frozen.py" <<EOF
VERSION_STRING = "openclose+$SHORT"
VERSION_TAG = "openclose+$SHORT"
DOCKER_TAG = "openclose-$SHORT"
GIT_URL = "https://github.com/searxng/searxng"
GIT_BRANCH = "master"
EOF
  "$PY" -m pip install --disable-pip-version-check --no-warn-script-location -q -r "$DEPS/searxng/app/requirements.txt"
  "$PY" -m compileall -q "$DEPS/searxng/app" >/dev/null
  rm -rf "$DEPS/searxng/python/lib/python3.12/test" "$DEPS/searxng/python/lib/python3.12/idlelib" "$DEPS/searxng/python/lib/python3.12/tkinter"
  # Smoke test: SearXNG must import. Its default settings refuse to start with
  # the placeholder secret key, so check with throwaway settings (the app
  # writes real ones, with a random key, when it runs).
  CHECK=$(mktemp)
  printf 'use_default_settings: true
server:
  secret_key: "build-check-only"
  limiter: false
valkey:
  url: false
' > "$CHECK"
  (cd "$DEPS/searxng/app" && PYTHONPATH=. SEARXNG_SETTINGS_PATH="$CHECK" "$PY" -c "import searx.webapp") >/dev/null 2>&1 ||
    { echo "SearXNG failed its import check"; rm -f "$CHECK"; exit 1; }
  rm -f "$CHECK"
  echo "$STAMP" > "$DEPS/searxng/.version"
fi

# ---------------------------------------------------------------- PDF reader
# pypdf reads PDF text correctly (custom font character maps included).
PYPDF=$(json scripts/deps.json "['pypdf']")
mkdir -p "$DEPS/pdf" && cp scripts/pdftext.py "$DEPS/pdf/"
"$DEPS/searxng/python/bin/python3" -c "import pypdf,sys; sys.exit(pypdf.__version__!='$PYPDF')" 2>/dev/null ||
  "$DEPS/searxng/python/bin/python3" -m pip install --disable-pip-version-check -q "pypdf==$PYPDF"

# ---------------------------------------------------------------- dictation
WHISPER=$(json scripts/deps.json "['dictation']['version']")
VOICE=$(json scripts/deps.json "['dictation']['model']")
DIR="$DEPS/dictation"
mkdir -p "$DIR"
fetch "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/$VOICE" "$CACHE/$VOICE"
echo "$(json scripts/deps.json "['dictation']['modelSHA256']")  $CACHE/$VOICE" | shasum -a 256 -c -
cp "$CACHE/$VOICE" "$DIR/model.bin"
cp scripts/dictation-LICENSE.txt "$DIR/"
if [ ! -x "$DIR/whisper-cli" ] || [ "$(cat "$DEPS/.dictation-version" 2>/dev/null)" != "$WHISPER" ]; then
  fetch "https://codeload.github.com/ggml-org/whisper.cpp/tar.gz/refs/tags/$WHISPER" "$CACHE/whisper-$WHISPER.tar.gz"
  echo "$(json scripts/deps.json "['dictation']['sourceSHA256']")  $CACHE/whisper-$WHISPER.tar.gz" | shasum -a 256 -c -
  SRC="$CACHE/whisper-$WHISPER-$ARCH"
  mkdir -p "$SRC"
  tar -xzf "$CACHE/whisper-$WHISPER.tar.gz" --strip-components 1 -C "$SRC"
  # Whisper is compiled here, so name the CPU: an x64 build on an Apple
  # Silicon Mac must not ship an arm64 binary.
  cmake -S "$SRC" -B "$SRC/build" -DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=OFF -DCMAKE_OSX_ARCHITECTURES="$OSX_ARCH" \
    -DWHISPER_BUILD_TESTS=OFF -DWHISPER_BUILD_SERVER=OFF -DGGML_NATIVE=OFF -DGGML_METAL=OFF -DGGML_OPENMP=OFF
  cmake --build "$SRC/build" --target whisper-cli --parallel 4
  cp "$SRC/build/bin/whisper-cli" "$DIR/"
  echo "$WHISPER" > "$DEPS/.dictation-version"
fi
"$DIR/whisper-cli" --help >/dev/null 2>&1

# ---------------------------------------------------------------- app
echo "Rendering icons ..."
go run ./tools/iconkit
echo "Running tests ..."
go test ./internal/...
echo "Building the app ..."
wails build -clean -platform "darwin/$GOARCH" -trimpath -ldflags "-X main.Version=$VERSION"

APP="$ROOT/build/bin/OpenClose.app"
[ -d "$APP" ] || { echo "app bundle not found"; exit 1; }
mkdir -p "$APP/Contents/Resources"
cp -a "$DEPS/llama" "$DEPS/searxng" "$DEPS/pdf" "$DEPS/dictation" "$APP/Contents/Resources/"

# ---------------------------------------------------------------- checks
# The engine must start from inside the bundle (catches a missing library).
rm -f "$APP/Contents/Resources/llama/.version" "$APP/Contents/Resources/searxng/.version"
# Static libraries are not needed at run time and cannot be notarized.
find "$APP/Contents/Resources" -name "*.a" -delete
"$APP/Contents/Resources/llama/llama-server" --version >/dev/null 2>&1 ||
  { echo "llama-server does not start from inside the app bundle"; exit 1; }

# ---------------------------------------------------------------- signing
# With MACOS_SIGN_IDENTITY set the app gets a Developer ID signature with the
# hardened runtime (required for notarization). Without it, everything is
# ad-hoc signed: Apple Silicon refuses to run unsigned code, but Gatekeeper
# still warns on first launch (see README for the user steps).
IDENTITY="${MACOS_SIGN_IDENTITY:-}"
ENT="$ROOT/build/darwin/entitlements.plist"
sign() {
  if [ -n "$IDENTITY" ]; then
    codesign --force --timestamp --options runtime --entitlements "$ENT" -s "$IDENTITY" "$1"
  else
    codesign --force -s - "$1"
  fi
}
if [ -n "$IDENTITY" ]; then echo "Signing with: $IDENTITY"; else echo "No signing identity: ad-hoc signing."; fi
# Every Mach-O file (engine, Python, compiled Python modules) is signed first,
# then the app itself, which seals the result.
find "$APP/Contents/Resources" -type f -print0 | while IFS= read -r -d '' f; do
  if file -b "$f" | grep -q "Mach-O"; then sign "$f"; fi
done
sign "$APP"
codesign --verify --deep --strict --verbose=2 "$APP"

notarize() {
  local out
  if ! out=$(xcrun notarytool submit "$1" --apple-id "$APPLE_ID" --team-id "$APPLE_TEAM_ID" --password "$APPLE_APP_PASSWORD" --wait 2>&1); then
    echo "$out"; return 1
  fi
  echo "$out"
  if ! echo "$out" | grep -q "status: Accepted"; then
    xcrun notarytool log "$(echo "$out" | awk '/^ *id:/{print $2; exit}')"       --apple-id "$APPLE_ID" --team-id "$APPLE_TEAM_ID" --password "$APPLE_APP_PASSWORD" || true
    return 1
  fi
}
NOTARIZE=0
if [ -n "$IDENTITY" ] && [ -n "${APPLE_ID:-}" ] && [ -n "${APPLE_TEAM_ID:-}" ] && [ -n "${APPLE_APP_PASSWORD:-}" ]; then NOTARIZE=1; fi
if [ -n "$IDENTITY" ] && [ "$NOTARIZE" = 0 ]; then echo "Signed but not notarized (no Apple ID secrets)."; fi

if [ "$NOTARIZE" = 1 ]; then
  echo "Notarizing the app ..."
  ZIP="$(mktemp -d)/app.zip"
  ditto -c -k --keepParent "$APP" "$ZIP"
  notarize "$ZIP"
  xcrun stapler staple "$APP"
fi

# ---------------------------------------------------------------- DMG
DMG="$ROOT/dist/OpenClose-$VERSION-macOS-$ARCH.dmg"
STAGE=$(mktemp -d)
cp -a "$APP" "$STAGE/"
cp "$ROOT/LICENSE" "$STAGE/License.txt"
cp "$ROOT/EULA.txt" "$STAGE/Terms of Use.txt"
ln -s /Applications "$STAGE/Applications"
rm -f "$DMG"
for try in 1 2 3; do   # hdiutil sometimes reports "Resource busy" on CI machines
  hdiutil create -volname "OpenClose" -srcfolder "$STAGE" -ov -format UDZO "$DMG" >/dev/null && break
  [ "$try" = 3 ] && { echo "could not create the DMG"; exit 1; }
  sleep 5
done
rm -rf "$STAGE"

if [ -n "$IDENTITY" ]; then codesign --force --timestamp -s "$IDENTITY" "$DMG"; fi
if [ "$NOTARIZE" = 1 ]; then
  echo "Notarizing the DMG ..."
  notarize "$DMG"
  xcrun stapler staple "$DMG"
  spctl -a -t open --context context:primary-signature -vv "$DMG" || true
fi

echo "Done: $DMG ($(du -h "$DMG" | cut -f1))"

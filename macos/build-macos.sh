#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
ROOT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
DIST_DIR="$ROOT_DIR/dist"
APP_NAME="Hello Codex.app"
APP_DIR="$DIST_DIR/$APP_NAME"
BIN_NAME="HelloCodex"

UNIVERSAL=false
MAKE_ZIP=false

for arg in "$@"; do
  case "$arg" in
    --universal) UNIVERSAL=true ;;
    --zip) MAKE_ZIP=true ;;
    *) echo "Unknown option: $arg"; exit 1 ;;
  esac
done

rm -rf "$APP_DIR"
mkdir -p "$APP_DIR/Contents/MacOS" "$APP_DIR/Contents/Resources"

echo "[1/4] Compiling macOS Swift menu-bar app..."
SWIFT_SRC=("$SCRIPT_DIR/Sources/main.swift" "$SCRIPT_DIR/Sources/WindowPresence.swift" "$SCRIPT_DIR/Sources/Startup.swift")
COMMON_FLAGS=(-swift-version 5 -O -framework Cocoa -framework WebKit)

if [ "$UNIVERSAL" = true ]; then
  ARM_BIN="$DIST_DIR/${BIN_NAME}-arm64"
  X64_BIN="$DIST_DIR/${BIN_NAME}-x86_64"
  swiftc "${COMMON_FLAGS[@]}" -target arm64-apple-macos13.0 "${SWIFT_SRC[@]}" -o "$ARM_BIN"
  swiftc "${COMMON_FLAGS[@]}" -target x86_64-apple-macos13.0 "${SWIFT_SRC[@]}" -o "$X64_BIN"
  lipo -create -output "$APP_DIR/Contents/MacOS/$BIN_NAME" "$ARM_BIN" "$X64_BIN"
  rm -f "$ARM_BIN" "$X64_BIN"
  echo "Built universal binary (arm64 + x86_64)."
else
  swiftc "${COMMON_FLAGS[@]}" "${SWIFT_SRC[@]}" -o "$APP_DIR/Contents/MacOS/$BIN_NAME"
  echo "Built native binary ($(uname -m))."
fi

echo "[2/4] Bundling Info.plist and splash animation resources..."
cp "$SCRIPT_DIR/Info.plist" "$APP_DIR/Contents/Info.plist"
cp "$ROOT_DIR/assets/splash.html" "$APP_DIR/Contents/Resources/splash.html"

echo "[3/4] Generating AppIcon.icns from assets/icon.png..."
if command -v sips >/dev/null 2>&1 && command -v iconutil >/dev/null 2>&1; then
  ICONSET="$DIST_DIR/AppIcon.iconset"
  rm -rf "$ICONSET"
  mkdir -p "$ICONSET"
  SRC_PNG="$ROOT_DIR/assets/icon.png"
  for sz in 16 32 128 256 512; do
    sips -z "$sz" "$sz" "$SRC_PNG" --out "$ICONSET/icon_${sz}x${sz}.png" >/dev/null
    sz2=$((sz * 2))
    sips -z "$sz2" "$sz2" "$SRC_PNG" --out "$ICONSET/icon_${sz}x${sz}@2x.png" >/dev/null
  done
  iconutil -c icns "$ICONSET" -o "$APP_DIR/Contents/Resources/AppIcon.icns"
  rm -rf "$ICONSET"
fi

echo "[4/4] Ad-hoc signing bundle..."
codesign --force --deep --sign - "$APP_DIR"
codesign --verify --strict "$APP_DIR"

echo "Built: $APP_DIR"

if [ "$MAKE_ZIP" = true ]; then
  ZIP_PATH="$DIST_DIR/Hello-Codex-macOS.zip"
  rm -f "$ZIP_PATH"
  STAGE="$DIST_DIR/macos-stage"
  rm -rf "$STAGE"
  mkdir -p "$STAGE"
  cp -R "$APP_DIR" "$STAGE/$APP_NAME"
  cp "$ROOT_DIR/Hello-Codex-Preview.html" "$STAGE/Hello-Codex-Preview.html"
  cp "$ROOT_DIR/README.md" "$STAGE/README.md"
  (cd "$STAGE" && ditto -c -k --sequesterRsrc . "$ZIP_PATH")
  rm -rf "$STAGE"
  echo "Packaged: $ZIP_PATH"
fi

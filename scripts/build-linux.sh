#!/usr/bin/env bash
#
# Build a self-contained Linux AppImage for Karsa (amd64 or arm64).
#
# Usage: scripts/build-linux.sh [amd64|arm64]   (default: amd64)
#
# Wails Linux builds need GTK/WebKit dev libraries and must run on Linux. Because
# cross-compiling GTK/WebKit is painful, each arch is built natively on a matching
# runner (amd64 on x86_64, arm64 on an aarch64 runner). This script:
#   1. Installs frontend + LLM sidecar npm dependencies.
#   2. Downloads an official Node.js Linux build for the target arch and bundles
#      the full runtime (node/npm/npx) so the app is self-contained.
#   3. Builds the Karsa binary via Wails.
#   4. Assembles an AppDir (binary + sidecar + node + desktop entry + icon).
#   5. Packages it into build/bin/Karsa-<arch>.AppImage with appimagetool.
#
# Prerequisites: Go 1.25+, Node.js (for npm), the Wails CLI, and the GTK/WebKit
# dev packages (libgtk-3-dev, libwebkit2gtk-4.1-dev). appimagetool is downloaded
# automatically if not on PATH.
set -euo pipefail

ARCH="${1:-amd64}"
NODE_VERSION="${NODE_VERSION:-22.19.0}"
RG_VERSION="${RG_VERSION:-15.1.0}"
WEBKIT_TAGS="${WEBKIT_TAGS:-webkit2_41}" # use webkit2gtk-4.1 (Ubuntu 24.04+)

case "$ARCH" in
	amd64) NODE_ARCH="x64"; IMG_ARCH="x86_64" ;;
	arm64) NODE_ARCH="arm64"; IMG_ARCH="aarch64" ;;
	*) echo "unsupported arch: $ARCH (use amd64 or arm64)"; exit 1 ;;
esac

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
APP_VERSION="${KARSA_VERSION:-${GITHUB_REF_NAME:-0.0.1}}"
APP_VERSION="${APP_VERSION#v}"
VERSION_LDFLAGS="-X github.com/jaylen/karsa/internal/app.version=$APP_VERSION"
BIN_DIR="$REPO_ROOT/build/bin"
APPDIR="$REPO_ROOT/build/linux/Karsa.AppDir"
SIDECAR_SRC="$REPO_ROOT/sidecar/llm-runtime"

step() { printf '\n==> %s\n' "$1"; }

cd "$REPO_ROOT"

# --- 1. Dependencies ---------------------------------------------------------
step "Installing frontend + sidecar dependencies"
node frontend/scripts/wails-install.mjs

# --- 2. Download + stage bundled Node ----------------------------------------
step "Fetching Node.js v$NODE_VERSION (linux-$NODE_ARCH)"
NODE_PKG="node-v$NODE_VERSION-linux-$NODE_ARCH"
NODE_TMP="${TMPDIR:-/tmp}/karsa-node-$NODE_VERSION-$NODE_ARCH"
if [ ! -x "$NODE_TMP/$NODE_PKG/bin/node" ]; then
	rm -rf "$NODE_TMP"
	mkdir -p "$NODE_TMP"
	curl -fsSL "https://nodejs.org/dist/v$NODE_VERSION/$NODE_PKG.tar.xz" |
		tar -xJ -C "$NODE_TMP"
fi
BUNDLED_NODE_DIR="$NODE_TMP/$NODE_PKG"
BUNDLED_NODE="$BUNDLED_NODE_DIR/bin/node"
[ -x "$BUNDLED_NODE" ] || { echo "node not found after extract"; exit 1; }

# --- 3. Download bundled ripgrep ----------------------------------------------
step "Fetching ripgrep v$RG_VERSION (linux)"
case "$ARCH" in
	amd64) RG_ARCH="x86_64-unknown-linux-musl" ;;
	arm64) RG_ARCH="aarch64-unknown-linux-gnu" ;;
	*) echo "unsupported arch for ripgrep: $ARCH"; exit 1 ;;
esac
RG_ARCHIVE="ripgrep-$RG_VERSION-$RG_ARCH.tar.gz"
RG_TMP="${TMPDIR:-/tmp}/karsa-rg-$RG_VERSION-$RG_ARCH"
if [ ! -x "$RG_TMP/rg" ]; then
	rm -rf "$RG_TMP"
	mkdir -p "$RG_TMP"
	curl --http1.1 -fsSL --retry 3 "https://github.com/BurntSushi/ripgrep/releases/download/$RG_VERSION/$RG_ARCHIVE" |
		tar -xz -C "$RG_TMP" --strip-components=1
fi
[ -x "$RG_TMP/rg" ] || { echo "rg not found after extract"; exit 1; }

# --- 4. Build the binary -----------------------------------------------------
step "Building Karsa (wails build linux/$ARCH)"
wails build -platform "linux/$ARCH" -tags "$WEBKIT_TAGS" -ldflags "$VERSION_LDFLAGS"
APP_BIN="$BIN_DIR/Karsa"
[ -f "$APP_BIN" ] || { echo "wails build did not produce $APP_BIN"; exit 1; }

# --- 4. Assemble the AppDir --------------------------------------------------
step "Assembling AppDir"
rm -rf "$APPDIR"
mkdir -p "$APPDIR/usr/bin"
cp "$APP_BIN" "$APPDIR/usr/bin/Karsa"

# Self-contained payload, mirroring the macOS/Windows layout so resolveNodeRuntime
# finds node at runtimeDir/../../node/bin/node.
rm -rf "$APPDIR/usr/bin/sidecar"
mkdir -p "$APPDIR/usr/bin/sidecar/llm-runtime"
cp -R "$SIDECAR_SRC/." "$APPDIR/usr/bin/sidecar/llm-runtime/"
rm -rf "$APPDIR/usr/bin/sidecar/llm-runtime/node_modules/.cache"
# Copy the full Node distribution so MCP stdio servers can use bundled npm/npx
# as well as the sidecar's node executable.
rm -rf "$APPDIR/usr/bin/node"
mkdir -p "$APPDIR/usr/bin/node"
cp -R "$BUNDLED_NODE_DIR/." "$APPDIR/usr/bin/node/"
chmod +x "$APPDIR/usr/bin/node/bin/node" "$APPDIR/usr/bin/node/bin/npm" "$APPDIR/usr/bin/node/bin/npx"
# resolveRipgrep finds rg at <exeDir>/rg/rg.
mkdir -p "$APPDIR/usr/bin/rg"
cp "$RG_TMP/rg" "$APPDIR/usr/bin/rg/rg"
chmod +x "$APPDIR/usr/bin/rg/rg"

# Icon (AppImage expects an icon at the AppDir root named after the desktop Icon=).
if [ -f "$REPO_ROOT/build/appicon.png" ]; then
	cp "$REPO_ROOT/build/appicon.png" "$APPDIR/karsa.png"
else
	echo "warning: build/appicon.png missing; AppImage will have no icon"
fi

cat > "$APPDIR/karsa.desktop" <<'EOF'
[Desktop Entry]
Type=Application
Name=Karsa
Exec=Karsa
Icon=karsa
Categories=Development;
Terminal=false
EOF

cat > "$APPDIR/AppRun" <<'EOF'
#!/bin/sh
HERE="$(dirname "$(readlink -f "$0")")"
exec "$HERE/usr/bin/Karsa" "$@"
EOF
chmod +x "$APPDIR/AppRun"

# --- 5. Package the AppImage -------------------------------------------------
step "Packaging AppImage ($IMG_ARCH)"
APPIMAGETOOL="$(command -v appimagetool || true)"
if [ -z "$APPIMAGETOOL" ]; then
	APPIMAGETOOL="$NODE_TMP/appimagetool-$IMG_ARCH.AppImage"
	if [ ! -x "$APPIMAGETOOL" ]; then
		curl -fsSL -o "$APPIMAGETOOL" \
			"https://github.com/AppImage/AppImageKit/releases/download/continuous/appimagetool-$IMG_ARCH.AppImage"
		chmod +x "$APPIMAGETOOL"
	fi
fi
# --appimage-extract-and-run avoids needing FUSE inside CI containers.
ARCH="$IMG_ARCH" "$APPIMAGETOOL" --appimage-extract-and-run "$APPDIR" "$BIN_DIR/Karsa-$IMG_ARCH.AppImage"

step "Done"
echo "AppImage: $BIN_DIR/Karsa-$IMG_ARCH.AppImage"

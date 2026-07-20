#!/usr/bin/env bash
#
# Build a self-contained macOS .dmg for Karsa (amd64 or arm64).
#
# Usage: scripts/build-macos.sh [amd64|arm64]   (default: host arch)
#
# Each arch is built natively on a matching runner (amd64 on an Intel runner,
# arm64 on Apple Silicon) to avoid cgo cross-compilation issues with the Cocoa
# window-controls code. This script:
#   1. Installs frontend + LLM sidecar npm dependencies.
#   2. Downloads an official Node.js macOS build for the target arch and bundles
#      the full runtime (node/npm/npx) so the app is self-contained.
#   3. Builds Karsa.app via Wails.
#   4. Bundles the sidecar runtime + node into the .app's Resources.
#   5. Signs and verifies the completed app bundle (ad-hoc by default).
#   6. Packages it into build/bin/Karsa-<arch>.dmg with hdiutil (no Finder/AppleScript
#      window styling, so it works headless in CI).
#
# Prerequisites: Go 1.25+, Node.js (for npm), the Wails CLI, Xcode command line tools.
set -euo pipefail

# Default to the host arch (uname -m: x86_64 -> amd64, arm64 -> arm64).
host_arch="$(uname -m)"
case "$host_arch" in
	x86_64) host_arch="amd64" ;;
	arm64 | aarch64) host_arch="arm64" ;;
esac
ARCH="${1:-$host_arch}"
NODE_VERSION="${NODE_VERSION:-22.19.0}"
RG_VERSION="${RG_VERSION:-15.1.0}"

case "$ARCH" in
	amd64) NODE_ARCH="x64" ;;
	arm64) NODE_ARCH="arm64" ;;
	*) echo "unsupported arch: $ARCH (use amd64 or arm64)"; exit 1 ;;
esac

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
APP_VERSION="${KARSA_VERSION:-0.0.1}"
APP_VERSION="${APP_VERSION#v}"
VERSION_LDFLAGS="-X github.com/jaylen/karsa/internal/app.version=$APP_VERSION"
BIN_DIR="$REPO_ROOT/build/bin"
APP="$BIN_DIR/Karsa.app"
RESOURCES="$APP/Contents/Resources"
SIDECAR_SRC="$REPO_ROOT/sidecar/llm-runtime"
DMG_TEMP="$REPO_ROOT/build/dmg_temp"
DMG_OUT="$BIN_DIR/Karsa-$ARCH.dmg"

step() { printf '\n==> %s\n' "$1"; }

cd "$REPO_ROOT"

# --- 1. Dependencies ---------------------------------------------------------
step "Installing frontend + sidecar dependencies"
node frontend/scripts/wails-install.mjs

# --- 2. Download bundled Node ------------------------------------------------
step "Fetching Node.js v$NODE_VERSION (darwin-$NODE_ARCH)"
NODE_PKG="node-v$NODE_VERSION-darwin-$NODE_ARCH"
NODE_TMP="${TMPDIR:-/tmp}/karsa-node-$NODE_VERSION-$NODE_ARCH"
if [ ! -x "$NODE_TMP/$NODE_PKG/bin/node" ]; then
	rm -rf "$NODE_TMP"
	mkdir -p "$NODE_TMP"
	curl -fsSL "https://nodejs.org/dist/v$NODE_VERSION/$NODE_PKG.tar.gz" |
		tar -xz -C "$NODE_TMP"
fi
BUNDLED_NODE_DIR="$NODE_TMP/$NODE_PKG"
BUNDLED_NODE="$BUNDLED_NODE_DIR/bin/node"
[ -x "$BUNDLED_NODE" ] || { echo "node not found after extract"; exit 1; }

# --- 3. Download bundled ripgrep ----------------------------------------------
step "Fetching ripgrep v$RG_VERSION (darwin)"
case "$ARCH" in
	amd64) RG_ARCH="x86_64" ;;
	arm64) RG_ARCH="aarch64" ;;
esac
RG_ARCHIVE="ripgrep-$RG_VERSION-$RG_ARCH-apple-darwin.tar.gz"
RG_TMP="${TMPDIR:-/tmp}/karsa-rg-$RG_VERSION-$RG_ARCH"
if [ ! -x "$RG_TMP/rg" ]; then
	rm -rf "$RG_TMP"
	mkdir -p "$RG_TMP"
	curl --http1.1 -fsSL --retry 3 "https://github.com/BurntSushi/ripgrep/releases/download/$RG_VERSION/$RG_ARCHIVE" |
		tar -xz -C "$RG_TMP" --strip-components=1
fi
[ -x "$RG_TMP/rg" ] || { echo "rg not found after extract"; exit 1; }

# --- 4. Build the app ---------------------------------------------------------
step "Building Karsa.app (wails build darwin/$ARCH)"
wails build -platform "darwin/$ARCH" -ldflags "$VERSION_LDFLAGS"
[ -d "$APP" ] || { echo "wails build did not produce $APP"; exit 1; }

# --- 4. Bundle the self-contained payload into Resources ---------------------
step "Bundling sidecar runtime + node/npm/npx + rg into the app"
rm -rf "$RESOURCES/sidecar/llm-runtime"
mkdir -p "$RESOURCES/sidecar/llm-runtime"
cp -R "$SIDECAR_SRC/." "$RESOURCES/sidecar/llm-runtime/"
rm -rf "$RESOURCES/sidecar/llm-runtime/node_modules/.cache"
# Layout mirrors the Makefile: resolveNodeRuntime finds node at
# runtimeDir/../../node/bin/node == Resources/node/bin/node. Copy the full
# Node distribution so MCP stdio servers can use bundled npm/npx as well.
rm -rf "$RESOURCES/node"
mkdir -p "$RESOURCES/node"
cp -R "$BUNDLED_NODE_DIR/." "$RESOURCES/node/"
chmod +x "$RESOURCES/node/bin/node" "$RESOURCES/node/bin/npm" "$RESOURCES/node/bin/npx"
# resolveRipgrep finds rg at Resources/rg/bin/rg.
mkdir -p "$RESOURCES/rg/bin"
cp "$RG_TMP/rg" "$RESOURCES/rg/bin/rg"
chmod +x "$RESOURCES/rg/bin/rg"

# --- 5. Sign the completed application bundle -------------------------------
step "Signing and verifying Karsa.app"
"$REPO_ROOT/scripts/sign-macos.sh" "$APP"

# --- 6. Package the dmg (headless-safe: plain hdiutil) -----------------------
step "Packaging dmg"
rm -rf "$DMG_TEMP"
mkdir -p "$DMG_TEMP"
cp -R "$APP" "$DMG_TEMP/"
ln -sf /Applications "$DMG_TEMP/Applications"
rm -f "$DMG_OUT"
hdiutil create -volname "Karsa" -srcfolder "$DMG_TEMP" -ov -format UDZO "$DMG_OUT"
rm -rf "$DMG_TEMP"

step "Done"
echo "dmg: $DMG_OUT"

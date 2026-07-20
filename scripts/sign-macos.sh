#!/usr/bin/env bash
# Sign and verify a completed macOS application bundle.
#
# By default this applies an ad-hoc signature, which seals Info.plist and all
# bundled resources but does not establish a trusted developer identity. To use
# a Developer ID certificate later, set MACOS_SIGN_IDENTITY to its full name.
set -euo pipefail

APP="${1:-}"
IDENTITY="${MACOS_SIGN_IDENTITY:--}"

if [ -z "$APP" ]; then
	echo "usage: $0 /path/to/Karsa.app" >&2
	exit 2
fi
if [ ! -d "$APP/Contents" ]; then
	echo "not a macOS application bundle: $APP" >&2
	exit 1
fi
if ! command -v codesign >/dev/null 2>&1; then
	echo "codesign not found; install the Xcode Command Line Tools" >&2
	exit 1
fi

if [ "$IDENTITY" = "-" ]; then
	echo "Applying complete ad-hoc signature to $APP"
	codesign --force --deep --sign - "$APP"
else
	echo "Signing $APP with: $IDENTITY"
	codesign --force --deep --options runtime --timestamp --sign "$IDENTITY" "$APP"
fi

echo "Verifying application bundle signature"
codesign --verify --deep --strict --verbose=4 "$APP"

CODE_RESOURCES="$APP/Contents/_CodeSignature/CodeResources"
if [ ! -f "$CODE_RESOURCES" ]; then
	echo "signature verification passed but $CODE_RESOURCES is missing" >&2
	exit 1
fi

if [ "$IDENTITY" = "-" ]; then
	echo "Ad-hoc signature is structurally valid (it is not notarized or trusted by Gatekeeper)."
else
	echo "Developer ID signature is valid. Notarization is still required for distribution."
fi

#!/bin/sh
# probed without installing:
#   curl -sL probed.noyevy.com | sh                         # quick VPS + IP check (~30 s)
#   curl -sL ip.probed.noyevy.com | sh                      # full dual-stack IP Region + Cleanliness (~8 s)
#   curl -sL full.probed.noyevy.com | sh                    # --full (~3-5 min)
#   curl -sL long.probed.noyevy.com | sh -s -- --duration 30m
#   wget -qO- probed.noyevy.com | sh -s -- --only net,ip --json result.json
#   curl -sL probed.noyevy.com | sh -s -- --install         # put the binary into /usr/local/bin (or ~/.local/bin)
# the binary goes to a temp dir, is verified against SHA256SUMS, runs and is removed.
# PROBED_VERSION=v1.0.0 pins a release.
set -e
REPO="noyevy/probed-cli"
VER="${PROBED_VERSION:-latest}"
DEFAULT_PROFILE="--long"   # replaced with --full / --long / --ip for subdomains

say() { printf '%s\n' "probed: $*" >&2; }

case "$(uname -s)" in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) say "only Linux and macOS are supported by the one-liner (got $(uname -s)); build from https://github.com/$REPO"; exit 1 ;;
esac
case "$(uname -m)" in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64|armv8*) arch=arm64 ;;
  *) say "unsupported architecture $(uname -m) (amd64 and arm64 are available)"; exit 1 ;;
esac

install=0
pick_default=1
for a in "$@"; do
  case "$a" in
    --install) install=1 ;;
    --quick|-q|--full|-f|--long|-l|--ip|--region|--ipregion|-i|--duration|--duration=*|-d|--version|-V|--help|-h) pick_default=0 ;;
  esac
done

name="probed-$os-$arch"
if [ "$VER" = latest ]; then base="https://github.com/$REPO/releases/latest/download"
else base="https://github.com/$REPO/releases/download/$VER"; fi

tmp=$(mktemp -d 2>/dev/null || mktemp -d -t probed)
trap 'rm -rf "$tmp"' EXIT
trap 'rm -rf "$tmp"; exit 130' INT TERM HUP

fetch() {
  if command -v curl >/dev/null 2>&1; then curl -fsSL --connect-timeout 10 --max-time 60 --retry 2 --retry-delay 1 "$1" -o "$2"
  elif command -v wget >/dev/null 2>&1; then wget -q --timeout=15 --tries=3 -O "$2" "$1"
  else say "curl or wget is required"; exit 1; fi
}

fetch "$base/$name" "$tmp/probed" || { say "failed to download $name"; exit 1; }
fetch "$base/SHA256SUMS" "$tmp/SHA256SUMS" || { say "failed to download SHA256SUMS"; exit 1; }
want=$(awk -v n="$name" '$2==n || $2=="*"n {print $1}' "$tmp/SHA256SUMS")
if command -v sha256sum >/dev/null 2>&1; then got=$(sha256sum "$tmp/probed" | awk '{print $1}')
elif command -v shasum >/dev/null 2>&1; then got=$(shasum -a 256 "$tmp/probed" | awk '{print $1}')
elif command -v openssl >/dev/null 2>&1; then got=$(openssl dgst -sha256 "$tmp/probed" | awk '{print $NF}')
else got=""; say "warning: no sha256 tool found, checksum not verified"; fi
if [ -n "$got" ] && [ "$want" != "$got" ]; then say "checksum mismatch for $name (want ${want:-none}, got $got)"; exit 1; fi
chmod +x "$tmp/probed"
# /tmp mounted noexec? move the binary somewhere executable
if ! "$tmp/probed" --version >/dev/null 2>&1; then
  alt="${XDG_CACHE_HOME:-$HOME/.cache}/probed.$$"
  mkdir -p "$alt" && mv "$tmp/probed" "$alt/probed" && rm -rf "$tmp" && tmp="$alt"
  "$tmp/probed" --version >/dev/null 2>&1 || { say "cannot execute the binary (noexec mount?)"; exit 1; }
fi

if [ "$install" = 1 ]; then
  if [ "$(id -u)" = 0 ]; then dst=/usr/local/bin; else dst="$HOME/.local/bin"; fi
  mkdir -p "$dst"
  mv "$tmp/probed" "$dst/probed"
  say "installed $dst/probed ($("$dst/probed" --version))"
  case ":$PATH:" in *":$dst:"*) ;; *) say "add $dst to PATH" ;; esac
  exit 0
fi

if [ "$pick_default" = 1 ] && [ -n "$DEFAULT_PROFILE" ]; then
  set -- "$DEFAULT_PROFILE" "$@"
fi
# no exec: the EXIT trap must remove the binary afterwards
"$tmp/probed" "$@" </dev/null || exit $?

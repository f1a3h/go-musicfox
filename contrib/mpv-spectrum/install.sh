#!/usr/bin/env bash
# Install this checkout for the current Linux user.
set -euo pipefail
cd "$(dirname "$0")/../.."
dest="$HOME/.local/lib/go-musicfox"
link="$HOME/.local/bin/musicfox"
if [[ -e "$link" || -L "$link" ]]; then
    [[ -L "$link" && $(readlink "$link") == "$dest"/*/musicfox ]] || {
        echo "Refusing to replace unrelated $link" >&2
        exit 1
    }
fi
mkdir -p "$dest" "$(dirname "$link")"
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
include=/usr/include
if [[ ! -f "$include/ladspa.h" ]]; then
    # On Arch, extract only the header after verifying the package against pacman.
    read -r hash url < <(pacman -Sp --print-format '%n %h %l' ladspa | awk '$1=="ladspa"{print $2,$3}')
    curl -fsSL --retry 2 "$url" -o "$tmp/ladspa.pkg"
    echo "$hash  $tmp/ladspa.pkg" | sha256sum -c -
    bsdtar -xf "$tmp/ladspa.pkg" -C "$tmp" usr/include/ladspa.h
    include="$tmp/usr/include"
fi
cc -O2 -fPIC -shared -I"$include" contrib/mpv-spectrum/tap.c -o "$tmp/foxtap.so"
go build -mod=vendor -trimpath -tags enable_global_hotkey,purego -o "$tmp/musicfox" ./cmd
mkdir "$tmp/root"
MUSICFOX_ROOT="$tmp/root" MUSICFOX_TEST_TAP="$tmp/foxtap.so" \
    go test -mod=vendor ./internal/player -run '^TestMPVTapPlayback$' -count=1
release="$dest/$(git rev-parse --short=12 HEAD)"
mkdir -p "$release"
install -m 755 "$tmp/foxtap.so" "$release/foxtap.so"
install -m 755 "$tmp/musicfox" "$release/musicfox"
ln -sfnT "$release/musicfox" "$link"
echo "Installed $link -> $release/musicfox"

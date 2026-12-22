#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
export MUSICFOX_REPO="$PWD"
exec ./contrib/mpv-spectrum/update-musicfox --install

# Linux mpv spectrum

Build from the repository root with Go, a C compiler, LADSPA headers
(Arch package `ladspa`) and mpv with the FFmpeg LADSPA filter.

```sh
mkdir -p bin
cc -O2 -fPIC -shared contrib/mpv-spectrum/tap.c -o bin/foxtap.so
go build -o bin/musicfox ./cmd
MUSICFOX_TEST_TAP="$PWD/bin/foxtap.so" go test ./internal/player -run TestMPVTapPlayback -count=1 -v
./bin/musicfox
```

Keep the trusted plugin next to the executable. Set `player.engine = "mpv"`
and enable `main.visualizer.enable` or the playback page spectrum.
The test uses a private IPC socket and silent output. It checks stereo PCM
against mpv's position through pause, resume, seeking and track replacement.
It does not measure display or hardware latency.

The original audio branch goes to mpv's output. A second branch converts to
48 kHz stereo and carries media time in a third channel. The plugin publishes
samples to an anonymous shared ring on file descriptor 3. No system audio
monitor, microphone or CAVA process is needed. Without the plugin or mpv
LADSPA support, musicfox uses regular mpv playback.

## User installation on Arch Linux

Run `./contrib/mpv-spectrum/install.sh` from the checkout. This builds both
files, runs the playback test, and links `~/.local/bin/musicfox` to the build
under `~/.local/lib/go-musicfox/<commit>/`. Put `~/.local/bin` first on PATH.
If the LADSPA header is missing, the installer downloads the Arch package
listed in the local pacman database and checks its SHA-256 before extraction.
No system package is replaced.

For subsequent updates from the fork on the feature branch:

```sh
git pull --ff-only && ./contrib/mpv-spectrum/install.sh
```

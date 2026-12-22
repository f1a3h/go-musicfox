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

## Arch Linux installation

Use a clean checkout of the `feature/mpv-spectrum` branch with `origin`
pointing at the fork and `upstream` at go-musicfox/go-musicfox.
Install base-devel, Go, Git, mpv, flac and alsa-lib. The build uses the
system LADSPA header if available, otherwise it extracts the header from
an Arch package verified against the local pacman database.

Run `./contrib/mpv-spectrum/install.sh` from the checkout. Approve replacement
of go-musicfox-git when pacman asks. Both the binary and plugin are installed
under `/usr/lib/go-musicfox-spectrum`. The launcher is `/usr/bin/musicfox`.
The old user installation is retired after package verification.
Run `rehash` in zsh after migration.

Run `update-musicfox` to fast-forward from the fork, merge upstream/master
locally, build and test an uncached revision, and install with pacman.
The default checkout is `~/Projects/go-musicfox`. Set `MUSICFOX_REPO` to
override it. Dirty checkouts and conflicts stop the update. Push merged
commits separately with `git push origin feature/mpv-spectrum`.

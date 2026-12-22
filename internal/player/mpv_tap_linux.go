package player

import (
	"bytes"
	"encoding/binary"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/buger/jsonparser"
	"golang.org/x/sys/unix"

	"github.com/go-musicfox/go-musicfox/internal/configs"
)

const (
	tapRate     = 48000
	tapCapacity = 262144
	tapBytes    = 8 + tapCapacity*12
)

type linuxTap struct {
	*PCMAnalyzer
	file              *os.File
	plugin            string
	data              []byte
	stop, done        chan struct{}
	mu                sync.Mutex
	paused, buffering bool
	anchor            time.Time
	position          float64
	floor, cursor     int64
	consume           func(float64, []float32, []float32)
}

func newMPVTap(bin string) mpvTap {
	if configs.AppConfig == nil {
		return nil
	}
	cfg := configs.AppConfig.Main
	page := cfg.PlaybackPage
	if !cfg.Visualizer.Enable && !(page.Enable && (page.ShowSpectrum || page.ShowCover && page.EnergyBreathing)) {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	plugin := filepath.Join(filepath.Dir(exe), "foxtap.so")
	if _, err = os.Stat(plugin); err != nil || strings.ContainsAny(plugin, "[],:;'\\") {
		return nil
	}
	options, err := exec.Command(bin, "--no-config", "--af=help").CombinedOutput()
	if err != nil || !bytes.Contains(options, []byte("ladspa")) {
		return nil
	}
	t, err := openTap(plugin, spectrumAnalysisInterval(cfg))
	if err != nil {
		slog.Warn("mpv PCM unavailable", "error", err)
		return nil
	}
	return t
}

func openTap(plugin string, interval time.Duration) (*linuxTap, error) {
	fd, err := unix.MemfdCreate("musicfox-pcm", unix.MFD_CLOEXEC)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), "musicfox-pcm")
	if err = file.Truncate(tapBytes); err != nil {
		file.Close()
		return nil, err
	}
	data, err := unix.Mmap(fd, 0, tapBytes, unix.PROT_READ, unix.MAP_SHARED)
	if err != nil {
		file.Close()
		return nil, err
	}
	t := &linuxTap{PCMAnalyzer: NewPCMAnalyzer(interval), file: file, data: data, plugin: plugin, stop: make(chan struct{}), done: make(chan struct{})}
	t.consume = t.NewConsumer()
	go t.run()
	return t, nil
}

func (t *linuxTap) attach(cmd *exec.Cmd) {
	cmd.ExtraFiles = []*os.File{t.file}
	// Keep the original audio format on the output branch. Channel three
	// carries media timestamps even when the decoder prerolls after a seek.
	cmd.Args = append(cmd.Args, "--af-add=lavfi=[asplit[out][tap];[tap]aresample=48000,aformat=channel_layouts=stereo,aeval=val(0)|val(1)|t:c=3.0,ladspa=file="+t.plugin+":plugin=foxtap,anullsink]")
}

func (t *linuxTap) event(msg string) {
	b := []byte(msg)
	event, _ := jsonparser.GetString(b, "event")
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.data == nil {
		return
	}
	switch event {
	case "start-file", "end-file", "seek":
		t.anchor = time.Time{}
		if event != "seek" {
			t.floor = t.head()
		}
		t.cursor = t.floor
		t.consume = t.NewConsumer()
	case "property-change":
		name, _ := jsonparser.GetString(b, "name")
		switch name {
		case "time-pos":
			if pos, err := jsonparser.GetFloat(b, "data"); err == nil {
				t.position = pos
				t.anchor = time.Now()
			}
		case "pause", "paused-for-cache":
			v, err := jsonparser.GetBoolean(b, "data")
			if err != nil {
				return
			}
			if !t.paused && !t.buffering && !t.anchor.IsZero() {
				t.position += time.Since(t.anchor).Seconds()
			}
			if name == "pause" {
				t.paused = v
			} else {
				t.buffering = v
			}
			if !t.anchor.IsZero() {
				t.anchor = time.Now()
			}
		}
	}
}

// Match the plugin's release store before reading the shared samples.
func (t *linuxTap) head() int64 {
	return int64(atomic.LoadUint64((*uint64)(unsafe.Pointer(&t.data[0]))))
}

func (t *linuxTap) sample(i int64, c int) float32 {
	return math.Float32frombits(binary.NativeEndian.Uint32(t.data[8+(i%tapCapacity)*12+int64(4*c):]))
}

func (t *linuxTap) run() {
	defer close(t.done)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	var l, r [2048]float32
	for {
		select {
		case <-t.stop:
			return
		case <-ticker.C:
			t.mu.Lock()
			t.feed(l[:], r[:])
			t.mu.Unlock()
		}
	}
}

func (t *linuxTap) feed(l, r []float32) {
	if t.paused || t.buffering || t.anchor.IsZero() {
		return
	}
	head := t.head()
	if head <= t.floor {
		return
	}
	pos := t.position + time.Since(t.anchor).Seconds()
	// Locate the audible window from the newest timestamp, never replay
	// missed frames when the consumer wakes up late.
	lag := float64(t.sample(head-1, 2)) - pos
	end := head - max(int64(math.Round(lag*tapRate)), 0)
	start := max(t.cursor, end-int64(len(l)), head-tapCapacity)
	if end <= start || math.Abs(float64(t.sample(end-1, 2))-pos) > .05 {
		return
	}
	// A seek can put two unrelated timestamps in one window.
	if math.Abs(float64(t.sample(start, 2))-pos) > .10 {
		return
	}
	n := end - start
	for i := range n {
		l[i] = t.sample(start+i, 0)
		r[i] = t.sample(start+i, 1)
	}
	if t.head()-start > tapCapacity {
		return
	}
	t.consume(tapRate, l[:n], r[:n])
	t.cursor = end
}

func (t *linuxTap) Close() {
	close(t.stop)
	<-t.done
	t.mu.Lock()
	defer t.mu.Unlock()
	unix.Munmap(t.data)
	t.data = nil
	t.file.Close()
	t.PCMAnalyzer.Close()
}

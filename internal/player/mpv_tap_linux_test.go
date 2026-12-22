package player

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/buger/jsonparser"
)

// The left channel encodes media time. Polarity identifies the track.
func rampTrack(t *testing.T, dir string, sign int) string {
	t.Helper()
	path := filepath.Join(dir, fmt.Sprintf("%d.wav", sign))
	// Leave room for mpv and the output device to buffer ahead after the seek.
	const frames = 15 * tapRate
	buf := make([]byte, 44+4*frames)
	copy(buf, "RIFF")
	copy(buf[8:], "WAVEfmt ")
	copy(buf[36:], "data")
	put := binary.LittleEndian.PutUint32
	put(buf[4:], uint32(len(buf)-8))
	put(buf[16:], 16)
	buf[20] = 1
	buf[22] = 2
	put(buf[24:], tapRate)
	put(buf[28:], 4*tapRate)
	buf[32] = 4
	buf[34] = 16
	put(buf[40:], 4*frames)
	for i := range frames {
		v := int16(sign * (1000 + i*2000/tapRate))
		binary.LittleEndian.PutUint16(buf[44+i*4:], uint16(v))
		binary.LittleEndian.PutUint16(buf[46+i*4:], uint16(-v))
	}
	if err := os.WriteFile(path, buf, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMPVTapPlayback(t *testing.T) {
	plugin := os.Getenv("MUSICFOX_TEST_TAP")
	if plugin == "" {
		t.Skip("set MUSICFOX_TEST_TAP to the absolute foxtap.so path")
	}
	dir := t.TempDir()
	first, second := rampTrack(t, dir, 1), rampTrack(t, dir, -1)
	tap, err := openTap(plugin, 20*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer tap.Close()
	sock := filepath.Join(dir, "mpv.sock")
	cmd := exec.Command("mpv", "--no-config", "--no-video", "--idle", "--audio-buffer=2", "--ao=null", "--ao-null-buffer=2", "--input-ipc-server="+sock)
	tap.attach(cmd)
	cmd.Stderr = os.Stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	var c net.Conn
	for range 100 {
		c, err = net.Dial("unix", sock)
		if err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(15 * time.Second))
	reader := bufio.NewScanner(c)
	send := func(command string) {
		t.Helper()
		if _, err := fmt.Fprintf(c, "{\"command\":[%s]}\n", command); err != nil {
			t.Fatal(err)
		}
	}
	for i, name := range []string{"time-pos", "pause", "paused-for-cache"} {
		send(fmt.Sprintf(`"observe_property",%d,%q`, i+1, name))
	}
	next := func() string {
		t.Helper()
		if !reader.Scan() {
			t.Fatalf("mpv IPC: %v", reader.Err())
		}
		msg := reader.Text()
		tap.event(msg)
		return msg
	}
	var raw RawSampleFrame
	check := func(label string, sign int, minPos float64) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		var pos, got float64
		var count int
		for time.Now().Before(deadline) {
			msg := []byte(next())
			name, _ := jsonparser.GetString(msg, "name")
			if name != "time-pos" {
				continue
			}
			pos, err = jsonparser.GetFloat(msg, "data")
			if err != nil || pos < minPos || label == "back" && pos > 6 {
				continue
			}
			raw = tap.RawSamples(raw)
			if raw.Count == 0 {
				continue
			}
			got = (raw.SamplesL[raw.Count-1]*float64(sign)*32768 - 1000) / 2000
			if math.Abs(got-pos) > .08 || math.Abs(raw.SamplesR[raw.Count-1]+raw.SamplesL[raw.Count-1]) > .0001 {
				t.Fatalf("%s position %.3f PCM %.3f", label, pos, got)
			}
			t.Logf("%s position %.3f PCM %.3f delta %.1f ms", label, pos, got, 1000*(got-pos))
			count++
			if count == 3 {
				return
			}
		}
		t.Fatalf("%s: insufficient PCM, position %.3f PCM %.3f", label, pos, got)
	}
	send(fmt.Sprintf(`"loadfile",%q,"replace"`, first))
	check("start", 1, .3)
	send(`"set_property","pause",true`)
	for !tap.paused {
		next()
	}
	before := tap.RawSamples(raw)
	if before.Count == 0 {
		t.Fatal("no PCM on pause")
	}
	last := before.SamplesL[before.Count-1]
	time.Sleep(500 * time.Millisecond)
	after := tap.RawSamples(raw)
	if after.Count != before.Count || after.SamplesL[after.Count-1] != last {
		t.Fatal("waveform advanced during pause")
	}
	send(`"set_property","pause",false`)
	for tap.paused {
		next()
	}
	check("resume", 1, 1)
	send(`"set_property","time-pos",7`)
	check("seek", 1, 7.15)
	send(`"set_property","time-pos",2`)
	check("back", 1, 2.15)
	send(fmt.Sprintf(`"loadfile",%q,"replace"`, second))
	for {
		msg := []byte(next())
		event, _ := jsonparser.GetString(msg, "event")
		if event == "start-file" {
			break
		}
	}
	check("replace", -1, .15)
}

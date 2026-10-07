package main

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Karaoke sends the microphone straight to the speakers while the music
// plays. The music is DRM audio inside Chromium, so we never touch it: a
// PipeWire loopback mixes the voice into the default sink next to it, which
// keeps the latency low enough to sing over. A second, lightweight capture of
// the mic drives the level meter.

const (
	karaokeNode = "amtui-karaoke"
	micRate     = 16000
	micChunk    = 320 // 20 ms
	maxMicGain  = 1.5
)

type Karaoke struct {
	mu     sync.Mutex
	loop   *exec.Cmd
	meter  *exec.Cmd
	stop   chan struct{}
	level  float64 // 0..1, smoothed
	gain   float64 // mic stream volume, 0..maxMicGain
	nodeID int     // PipeWire id of the loopback's capture stream, 0 = unknown
}

func NewKaraoke() *Karaoke { return &Karaoke{gain: loadMicGain()} }

func (k *Karaoke) On() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.loop != nil
}

func (k *Karaoke) Start() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.loop != nil {
		return nil
	}
	if _, err := exec.LookPath("pw-loopback"); err != nil {
		return errors.New("karaoke needs PipeWire (pw-loopback not found)")
	}
	// Mono in, mono out: PipeWire upmixes the voice to both speakers.
	args := []string{"--name", karaokeNode, "--channels", "1", "--channel-map", "[ MONO ]",
		"--latency", "10", "--capture-props", `{ node.description = "amtui karaoke (mic)" }`,
		"--playback-props", `{ node.description = "amtui karaoke (voice)" media.role = "Music" }`}
	src, sink := karaokeDevices()
	if src != "" {
		args = append(args, "--capture", src)
	}
	if sink != "" {
		args = append(args, "--playback", sink)
	}
	loop := exec.Command("pw-loopback", args...)
	// Never outlive the TUI, even if it is killed.
	loop.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	if err := loop.Start(); err != nil {
		return err
	}
	k.loop, k.nodeID, k.level = loop, 0, 0
	k.stop = make(chan struct{})
	go k.applyGain(k.gain)

	if meter := micCaptureCmd(src); meter != nil {
		meter.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
		if out, err := meter.StdoutPipe(); err == nil && meter.Start() == nil {
			k.meter = meter
			go k.runMeter(bufio.NewReaderSize(out, 4096), k.stop)
		}
	}
	return nil
}

func (k *Karaoke) Stop() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.loop == nil {
		return
	}
	close(k.stop)
	for _, c := range []*exec.Cmd{k.loop, k.meter} {
		if c != nil {
			c.Process.Kill()
			c.Wait()
		}
	}
	k.loop, k.meter, k.nodeID, k.level = nil, nil, 0, 0
}

// Level is the current mic loudness, 0..1.
func (k *Karaoke) Level() float64 {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.level
}

func (k *Karaoke) Gain() float64 {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.gain
}

// AddGain changes the voice volume and returns the new value.
func (k *Karaoke) AddGain(d float64) float64 {
	k.mu.Lock()
	g := math.Round(math.Max(0, math.Min(maxMicGain, k.gain+d))*100) / 100
	k.gain = g
	on := k.loop != nil
	k.mu.Unlock()
	saveMicGain(g)
	if on {
		go k.applyGain(g)
	}
	return g
}

// applyGain sets the loopback's capture-stream volume. The stream shows up a
// moment after pw-loopback starts, so look it up until it is there.
func (k *Karaoke) applyGain(g float64) {
	for try := 0; try < 20; try++ {
		k.mu.Lock()
		id, on := k.nodeID, k.loop != nil
		k.mu.Unlock()
		if !on {
			return
		}
		if id == 0 {
			id = findNode("input." + karaokeNode)
			k.mu.Lock()
			k.nodeID = id
			k.mu.Unlock()
		}
		if id != 0 && exec.Command("wpctl", "set-volume", "-l", fmt.Sprint(maxMicGain), strconv.Itoa(id), fmt.Sprintf("%.2f", g)).Run() == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (k *Karaoke) runMeter(r io.Reader, stop chan struct{}) {
	buf := make([]int16, micChunk)
	for {
		select {
		case <-stop:
			return
		default:
		}
		if err := binary.Read(r, binary.LittleEndian, buf); err != nil {
			return
		}
		v := micLevel(buf)
		k.mu.Lock()
		// Fast attack, slow release, like a VU meter.
		if v > k.level {
			k.level = v
		} else {
			k.level = k.level*0.85 + v*0.15
		}
		k.mu.Unlock()
	}
}

// micLevel maps a chunk's RMS onto 0..1 over a -50..0 dBFS scale.
func micLevel(s []int16) float64 {
	if len(s) == 0 {
		return 0
	}
	sum := 0.0
	for _, v := range s {
		f := float64(v) / 32768
		sum += f * f
	}
	rms := math.Sqrt(sum / float64(len(s)))
	if rms <= 0 {
		return 0
	}
	return math.Max(0, math.Min(1, (20*math.Log10(rms)+50)/50))
}

func micCaptureCmd(src string) *exec.Cmd {
	if _, err := exec.LookPath("pw-record"); err == nil {
		args := []string{"--format", "s16", "--rate", strconv.Itoa(micRate), "--channels", "1", "--latency", "20ms"}
		if src != "" {
			args = append(args, "--target", src)
		}
		return exec.Command("pw-record", append(args, "-")...)
	}
	if _, err := exec.LookPath("parec"); err == nil {
		return exec.Command("parec", "-d", "@DEFAULT_SOURCE@", "--format=s16le", "--rate="+strconv.Itoa(micRate), "--channels=1", "--raw", "--latency-msec=20")
	}
	return nil
}

// karaokeDevices picks the mic and speakers to connect, or "" for PipeWire's
// default. Some setups (a VM's audio bridge, for one) put a virtual device in
// front of the real one: a loopback whose stream half, "input.<source>" or
// "output.<sink>", points at the hardware through target.object. Every such
// hop costs a full graph cycle of delay, so karaoke goes to the device behind.
func karaokeDevices() (src, sink string) {
	dump, err := exec.Command("pw-dump").Output()
	if err != nil {
		return "", ""
	}
	for kind, out := range map[string]*string{"source": &src, "sink": &sink} {
		b, err := exec.Command("pactl", "get-default-"+kind).Output()
		if err != nil {
			continue
		}
		dir := map[string]string{"source": "input", "sink": "output"}[kind]
		if name := strings.TrimSpace(string(b)); name != "" {
			*out = realDevice(dump, name, dir)
		}
	}
	return src, sink
}

// realDevice follows virtual-device hops from name (at most a few) and
// returns the node at the end of the chain.
func realDevice(dump []byte, name, dir string) string {
	props := nodeProps(dump)
	for hop := 0; hop < 4; hop++ {
		p, ok := props[dir+"."+name]
		if !ok {
			break
		}
		t, _ := p["target.object"].(string)
		if _, exists := props[t]; t == "" || !exists || t == name {
			break
		}
		name = t
	}
	return name
}

func nodeProps(dump []byte) map[string]map[string]any {
	var objs []struct {
		ID   int `json:"id"`
		Info struct {
			Props map[string]any `json:"props"`
		} `json:"info"`
	}
	json.Unmarshal(dump, &objs)
	out := map[string]map[string]any{}
	for _, o := range objs {
		if n, _ := o.Info.Props["node.name"].(string); n != "" {
			o.Info.Props["object.id"] = o.ID
			out[n] = o.Info.Props
		}
	}
	return out
}

// findNode returns the PipeWire id of the node with this node.name, or 0.
func findNode(name string) int {
	out, err := exec.Command("pw-dump").Output()
	if err != nil {
		return 0
	}
	return nodeIDByName(out, name)
}

func nodeIDByName(dump []byte, name string) int {
	id, _ := nodeProps(dump)[name]["object.id"].(int)
	return id
}

func micGainFile() string { return filepath.Join(dataDir(), "karaoke-gain") }

func loadMicGain() float64 {
	data, err := os.ReadFile(micGainFile())
	if err != nil {
		return 1
	}
	g, err := strconv.ParseFloat(strings.TrimSpace(string(data)), 64)
	if err != nil || g < 0 || g > maxMicGain {
		return 1
	}
	return g
}

func saveMicGain(g float64) {
	os.MkdirAll(dataDir(), 0o755)
	os.WriteFile(micGainFile(), []byte(fmt.Sprintf("%.2f\n", g)), 0o644)
}

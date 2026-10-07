package main

import (
	"bufio"
	"encoding/binary"
	"io"
	"math"
	"math/cmplx"
	"os/exec"
	"strings"
	"sync"
	"syscall"
)

// Analyzer listens to what the speakers are playing (the default sink's
// monitor, like cava does) and turns it into spectrum bands. The music itself
// is DRM-protected inside Chromium, so the monitor is the only honest source.

const (
	sampleRate = 44100
	fftSize    = 2048
	hopSize    = 512
	numBands   = 96
)

type Analyzer struct {
	mu       sync.Mutex
	bands    [numBands]float64
	wave     [fftSize]float64 // the latest raw samples, for the oscilloscope
	live     bool             // true while real audio is arriving
	gain     float64
	waveGain float64
	cmd      *exec.Cmd
	stop     chan struct{}
}

func NewAnalyzer() *Analyzer { return &Analyzer{gain: 1} }

func captureCmd() *exec.Cmd {
	if _, err := exec.LookPath("pw-record"); err == nil {
		sink := ""
		if out, err := exec.Command("pactl", "get-default-sink").Output(); err == nil {
			sink = strings.TrimSpace(string(out))
		}
		args := []string{"--format", "s16", "--rate", "44100", "--channels", "1", "--latency", "20ms"}
		if sink != "" {
			args = append(args, "--target", sink)
		}
		return exec.Command("pw-record", append(args, "-")...)
	}
	if _, err := exec.LookPath("parec"); err == nil {
		return exec.Command("parec", "-d", "@DEFAULT_MONITOR@", "--format=s16le", "--rate=44100", "--channels=1", "--raw", "--latency-msec=20")
	}
	return nil
}

func (a *Analyzer) Start() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cmd != nil {
		return
	}
	cmd := captureCmd()
	if cmd == nil {
		return
	}
	// Never outlive the TUI, even if it is killed.
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	if err := cmd.Start(); err != nil {
		return
	}
	a.cmd = cmd
	a.stop = make(chan struct{})
	go a.run(bufio.NewReaderSize(out, 8192), a.stop)
}

func (a *Analyzer) Stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cmd == nil {
		return
	}
	close(a.stop)
	a.cmd.Process.Kill()
	a.cmd.Wait()
	a.cmd = nil
	a.live = false
}

// Wave returns the most recent samples (-1..1) scaled by the current gain.
func (a *Analyzer) Wave() ([fftSize]float64, float64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.wave, a.waveGain
}

// Bands returns the current levels (0..1) and whether they come from real audio.
func (a *Analyzer) Bands() ([numBands]float64, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.bands, a.live
}

func (a *Analyzer) run(r io.Reader, stop chan struct{}) {
	window := make([]float64, fftSize)
	for i := range window {
		window[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(fftSize-1))
	}
	edges := bandEdges()
	ring := make([]float64, fftSize)
	buf := make([]int16, hopSize)
	spec := make([]complex128, fftSize)
	for {
		select {
		case <-stop:
			return
		default:
		}
		if err := binary.Read(r, binary.LittleEndian, buf); err != nil {
			return
		}
		copy(ring, ring[hopSize:])
		for i, s := range buf {
			ring[fftSize-hopSize+i] = float64(s) / 32768
		}
		for i := range spec {
			spec[i] = complex(ring[i]*window[i], 0)
		}
		fft(spec)

		var out [numBands]float64
		peak := 0.0
		for b := 0; b < numBands; b++ {
			lo, hi := edges[b], edges[b+1]
			sum := 0.0
			for k := lo; k < hi; k++ {
				sum += cmplx.Abs(spec[k])
			}
			v := sum / float64(hi-lo)
			// Tilt up the highs, which are naturally much quieter.
			v *= 1 + 3*float64(b)/numBands
			out[b] = v
			if v > peak {
				peak = v
			}
		}
		a.mu.Lock()
		copy(a.wave[:], ring)
		amp := 0.0
		for _, v := range ring[fftSize-hopSize:] {
			amp = math.Max(amp, math.Abs(v))
		}
		if amp > a.waveGain {
			a.waveGain = amp
		} else {
			a.waveGain = math.Max(a.waveGain*0.995, 0.02)
		}
		// Automatic gain: chase the loudest band, release slowly.
		if peak > a.gain {
			a.gain = peak
		} else {
			a.gain = math.Max(a.gain*0.997, 0.05)
		}
		for b := range out {
			v := out[b] / a.gain
			a.bands[b] = math.Pow(math.Min(1, v), 0.6)
		}
		a.live = peak > 0.01
		a.mu.Unlock()
	}
}

// bandEdges spaces the bands logarithmically from 40 Hz to 16 kHz.
func bandEdges() []int {
	edges := make([]int, numBands+1)
	lo, hi := math.Log(40), math.Log(16000)
	prev := 0
	for i := 0; i <= numBands; i++ {
		f := math.Exp(lo + (hi-lo)*float64(i)/numBands)
		k := int(f * fftSize / sampleRate)
		if k <= prev {
			k = prev + 1
		}
		edges[i] = k
		prev = k
	}
	return edges
}

// fft is an in-place iterative radix-2 Cooley-Tukey transform.
func fft(a []complex128) {
	n := len(a)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			a[i], a[j] = a[j], a[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		w := cmplx.Exp(complex(0, -2*math.Pi/float64(size)))
		for start := 0; start < n; start += size {
			wk := complex(1, 0)
			for k := 0; k < size/2; k++ {
				u := a[start+k]
				v := a[start+k+size/2] * wk
				a[start+k] = u + v
				a[start+k+size/2] = u - v
				wk *= w
			}
		}
	}
}

package main

import (
	"math"
	"testing"
)

func TestMicLevel(t *testing.T) {
	if v := micLevel(make([]int16, micChunk)); v != 0 {
		t.Fatalf("silence = %v, want 0", v)
	}
	full := make([]int16, micChunk)
	for i := range full {
		full[i] = 32767
		if i%2 == 1 {
			full[i] = -32768
		}
	}
	if v := micLevel(full); v < 0.99 {
		t.Fatalf("full scale = %v, want ~1", v)
	}
	// A -25 dBFS sine sits mid-scale.
	mid := make([]int16, micChunk)
	amp := math.Pow(10, -25.0/20) * math.Sqrt2 * 32767
	for i := range mid {
		mid[i] = int16(amp * math.Sin(2*math.Pi*440*float64(i)/micRate))
	}
	if v := micLevel(mid); math.Abs(v-0.5) > 0.03 {
		t.Fatalf("-25 dBFS = %v, want ~0.5", v)
	}
}

func TestNodeIDByName(t *testing.T) {
	dump := []byte(`[{"id":3,"info":{"props":{"node.name":"alsa_output"}}},
		{"id":41,"info":{"props":{"node.name":"output.amtui-karaoke"}}},
		{"id":42,"info":{"props":{"node.name":"input.amtui-karaoke"}}},
		{"id":7,"info":null}]`)
	if id := nodeIDByName(dump, "input.amtui-karaoke"); id != 42 {
		t.Fatalf("id = %d, want 42", id)
	}
	if id := nodeIDByName(dump, "missing"); id != 0 {
		t.Fatalf("missing node id = %d, want 0", id)
	}
}

func TestRealDevice(t *testing.T) {
	dump := []byte(`[
		{"id":1,"info":{"props":{"node.name":"alsa_input.hw"}}},
		{"id":2,"info":{"props":{"node.name":"alsa_output.hw"}}},
		{"id":3,"info":{"props":{"node.name":"vm_in"}}},
		{"id":4,"info":{"props":{"node.name":"input.vm_in","target.object":"alsa_input.hw"}}},
		{"id":5,"info":{"props":{"node.name":"vm_out"}}},
		{"id":6,"info":{"props":{"node.name":"output.vm_out","target.object":"alsa_output.hw"}}},
		{"id":7,"info":{"props":{"node.name":"follows_default"}}},
		{"id":8,"info":{"props":{"node.name":"output.follows_default"}}},
		{"id":9,"info":{"props":{"node.name":"dangling"}}},
		{"id":10,"info":{"props":{"node.name":"output.dangling","target.object":"gone"}}}]`)
	cases := []struct{ name, dir, want string }{
		{"vm_in", "input", "alsa_input.hw"},
		{"vm_out", "output", "alsa_output.hw"},
		{"alsa_output.hw", "output", "alsa_output.hw"}, // already real
		{"follows_default", "output", "follows_default"},
		{"dangling", "output", "dangling"}, // target not present
		{"vm_out", "input", "vm_out"},      // wrong direction is not a hop
	}
	for _, c := range cases {
		if got := realDevice(dump, c.name, c.dir); got != c.want {
			t.Errorf("realDevice(%q, %q) = %q, want %q", c.name, c.dir, got, c.want)
		}
	}
}

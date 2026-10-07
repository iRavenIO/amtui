package main

import (
	"os"
	"testing"
	"time"
)

// Starts the real PipeWire loopback; run with KARAOKE_LIVE=1.
func TestKaraokeLive(t *testing.T) {
	if os.Getenv("KARAOKE_LIVE") == "" {
		t.Skip("set KARAOKE_LIVE=1")
	}
	k := &Karaoke{gain: 0.5}
	if err := k.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond)
	if findNode("input."+karaokeNode) == 0 || findNode("output."+karaokeNode) == 0 {
		t.Fatal("loopback nodes did not appear")
	}
	k.mu.Lock()
	id := k.nodeID
	k.mu.Unlock()
	if id == 0 {
		t.Fatal("gain was never applied to the capture stream")
	}
	t.Logf("capture node %d, level %.2f", id, k.Level())
	k.Stop()
	time.Sleep(300 * time.Millisecond)
	if findNode("input."+karaokeNode) != 0 {
		t.Fatal("loopback still present after Stop")
	}
}

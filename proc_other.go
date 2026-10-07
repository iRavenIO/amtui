//go:build !linux

package main

import "os/exec"

// deathSig is Linux-only (Pdeathsig); elsewhere children are stopped by Stop.
func deathSig(cmd *exec.Cmd) {}

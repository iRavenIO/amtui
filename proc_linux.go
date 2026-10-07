package main

import (
	"os/exec"
	"syscall"
)

// deathSig makes the child die with amtui, even if amtui is killed.
func deathSig(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}

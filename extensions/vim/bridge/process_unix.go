//go:build !windows

package main

import "os/exec"

func startOwned(cmd *exec.Cmd) (func(), error) {
	return func() {}, cmd.Start()
}

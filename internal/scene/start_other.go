//go:build !linux

package scene

import "os/exec"

var gpuFlags = []string{"--ignore-gpu-blocklist", "--enable-gpu"}

func startTied(cmd *exec.Cmd) (stop func(), err error) {
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return func() { _ = cmd.Process.Kill() }, nil
}

func ways() [][]string { return [][]string{nil, nil} }

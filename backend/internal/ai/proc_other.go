//go:build !unix

package ai

import "os/exec"

func configureSubprocessGroup(cmd *exec.Cmd) {}

func killSubprocessGroup(cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

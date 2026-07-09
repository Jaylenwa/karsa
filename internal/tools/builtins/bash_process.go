//go:build !unix && !windows

package builtins

import (
	"context"
	"os/exec"
)

func runBashCommand(ctx context.Context, cmd *exec.Cmd) error {
	return cmd.Run()
}

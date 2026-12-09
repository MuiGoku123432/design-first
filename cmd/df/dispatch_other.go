//go:build !unix

package main

import "os/exec"

// CommandContext provides direct-process cancellation on these platforms.
func configureAdapterCancellation(cmd *exec.Cmd) {}

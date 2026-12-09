package main

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

type hostCapabilities struct {
	Host        string   `json:"host"`
	Executable  string   `json:"executable,omitempty"`
	Version     string   `json:"version,omitempty"`
	Status      string   `json:"status"`
	Documented  []string `json:"documented_events"`
	Enforcement string   `json:"enforcement"`
	Fallback    string   `json:"fallback"`
}

// Version discovery alone cannot prove that a particular project loaded its
// hooks or that the host routes a given tool through its pre-execution hook.
func doctor() ([]byte, error) {
	var report []hostCapabilities
	for _, host := range []string{"codex", "claude"} {
		c := hostCapabilities{Host: host, Status: "unavailable", Documented: []string{"SessionStart", "PreToolUse", "PostToolUse", "PreCompact"}, Enforcement: "unverified", Fallback: "Use signed CLI and protected integration checks. Use an independently read-only or isolated session for review."}
		path, err := exec.LookPath(host)
		if err == nil {
			c.Executable = path
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			out, err := exec.CommandContext(ctx, path, "--version").Output()
			cancel()
			if err != nil {
				c.Status = "version_check_failed"
			} else {
				c.Status = "installed"
				c.Version = strings.TrimSpace(string(out))
			}
		}
		report = append(report, c)
	}
	return encode(report)
}

package main

import (
	"fmt"
	"runtime/debug"
)

func buildVersion() ([]byte, error) {
	b, ok := debug.ReadBuildInfo()
	if !ok {
		return nil, fmt.Errorf("Go build information unavailable")
	}
	revision := "unknown"
	modified := false
	for _, setting := range b.Settings {
		switch setting.Key {
		case "vcs.revision":
			revision = setting.Value
		case "vcs.modified":
			modified = setting.Value == "true"
		}
	}
	return encode(struct {
		Module   string `json:"module"`
		Version  string `json:"version"`
		Revision string `json:"revision"`
		Modified bool   `json:"modified"`
	}{b.Main.Path, b.Main.Version, revision, modified})
}

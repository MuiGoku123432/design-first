// Package sdk defines the portable, data-only Design First extension contract.
package sdk

import (
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"time"
)

const Version = "1.0.0"
const Harness = "1.0.0" // Version of the extension host contract.
const Catalog = "research.catalog"
const Handoff = "execution.handoff"

type Pin struct {
	ID      string   `json:"id"`
	Version string   `json:"version"`
	SHA256  string   `json:"sha256"`
	Grants  []string `json:"grants"`
}

type Lock struct {
	Format     int    `json:"format"`
	Harness    string `json:"harness"`
	SDK        string `json:"sdk"`
	Extensions []Pin  `json:"extensions"`
}

type Source struct {
	ID         string `json:"id"`
	Text       string `json:"text"`
	Identifier string `json:"identifier"`
	Retrieved  string `json:"retrieved"`
}

// FileCheck names one expected, regular Git blob for an approved requirement.
type FileCheck struct {
	Requirement string `json:"requirement"`
	Path        string `json:"path"`
	Blob        string `json:"blob"`
}
type Package struct {
	ID         string      `json:"id"`
	Version    string      `json:"version"`
	Harness    string      `json:"harness"`
	SDK        string      `json:"sdk"`
	Capability string      `json:"capability"`
	Scopes     []string    `json:"scopes"`
	Catalog    []Source    `json:"catalog,omitempty"`
	Checks     []FileCheck `json:"checks,omitempty"`
}

var namePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,79}$`)
var versionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
var digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (l Lock) Validate() error {
	if l.Format != 1 || l.SDK != Version || l.Harness != Harness || len(l.Extensions) == 0 || len(l.Extensions) > 64 {
		return fmt.Errorf("incompatible or empty extension lock")
	}
	seen := map[string]bool{}
	for _, p := range l.Extensions {
		if !namePattern.MatchString(p.ID) || !versionPattern.MatchString(p.Version) || !digestPattern.MatchString(p.SHA256) || seen[p.ID] {
			return fmt.Errorf("invalid or duplicate lock entry %q", p.ID)
		}
		seen[p.ID] = true
	}
	return nil
}

// Validate binds the package identity, configuration, and requested scope to its lock.
func (p Package) Validate(pin Pin) error {
	if p.ID != pin.ID || p.Version != pin.Version || p.SDK != Version || p.Harness != Harness {
		return fmt.Errorf("%s: incompatible package identity or version", pin.ID)
	}
	var scopes []string
	switch p.Capability {
	case Catalog:
		scopes = []string{"catalog.read"}
		if len(p.Checks) > 0 {
			return fmt.Errorf("%s: unexpected delivery checks", p.ID)
		}
		if len(p.Catalog) == 0 {
			return fmt.Errorf("%s: empty catalog", p.ID)
		}
		seen := map[string]bool{}
		for _, s := range p.Catalog {
			if !namePattern.MatchString(s.ID) || !strings.HasPrefix(s.ID, "source-") || s.ID == "source-" || strings.TrimSpace(s.Text) == "" || strings.TrimSpace(s.Identifier) == "" || seen[s.ID] {
				return fmt.Errorf("%s: invalid catalog source %q", p.ID, s.ID)
			}
			if _, err := time.Parse(time.DateOnly, s.Retrieved); err != nil {
				return fmt.Errorf("%s: invalid retrieval date: %w", p.ID, err)
			}
			seen[s.ID] = true
		}
	case Handoff:
		scopes = []string{"handoff.read"}
		if len(p.Checks) > 0 {
			scopes = append(scopes, "delivery.blob-id")
			seen := map[[2]string]bool{}
			for _, c := range p.Checks {
				key := [2]string{c.Requirement, c.Path}
				if !namePattern.MatchString(c.Requirement) || !strings.HasPrefix(c.Requirement, "requirement-") || c.Requirement == "requirement-" || !fs.ValidPath(c.Path) || c.Path == "." || strings.ContainsAny(c.Path, "\x00\n\r\\") || seen[key] || (len(c.Blob) != 40 && len(c.Blob) != 64) || strings.Trim(c.Blob, "0123456789abcdef") != "" {
					return fmt.Errorf("%s: invalid delivery check for %q", p.ID, c.Requirement)
				}
				seen[key] = true
			}
		}
		if len(p.Catalog) > 0 {
			return fmt.Errorf("%s: unexpected catalog", p.ID)
		}
	default:
		return fmt.Errorf("%s: unsupported capability %q", p.ID, p.Capability)
	}
	if !slices.Equal(pin.Grants, scopes) || !slices.Equal(p.Scopes, scopes) {
		return fmt.Errorf("%s: scope is undeclared or exceeds grant", p.ID)
	}
	return nil
}

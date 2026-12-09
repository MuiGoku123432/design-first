package main

import (
	"fmt"
	"strings"
	"time"
)

type researchSource struct {
	Identifier string `json:"identifier"`
	Retrieved  string `json:"retrieved"`
}

type citation struct {
	Source   string `json:"source"`
	Relation string `json:"relation"`
	Locator  string `json:"locator"`
}

type researchClaim struct {
	Basis     string     `json:"basis"`
	Rationale string     `json:"rationale"`
	Citations []citation `json:"citations,omitempty"`
	Gap       string     `json:"gap,omitempty"`
}

func validateResearch(name string, r record) error {
	switch r.Kind {
	case "source":
		if r.Source == nil || r.Claim != nil || strings.TrimSpace(r.Source.Identifier) == "" {
			return fmt.Errorf("%s: source needs an identifier", name)
		}
		if _, err := time.Parse(time.DateOnly, r.Source.Retrieved); err != nil {
			return fmt.Errorf("%s: retrieved must be a YYYY-MM-DD date", name)
		}
	case "claim":
		if r.Claim == nil || r.Source != nil || strings.TrimSpace(r.Claim.Rationale) == "" {
			return fmt.Errorf("%s: claim needs a rationale", name)
		}
		switch r.Claim.Basis {
		case "reported", "measured", "inferred", "speculative":
		default:
			return fmt.Errorf("%s: unknown claim basis %q", name, r.Claim.Basis)
		}
		if len(r.Claim.Citations) == 0 && strings.TrimSpace(r.Claim.Gap) == "" {
			return fmt.Errorf("%s: claim needs a citation or explicit evidence gap", name)
		}
	default:
		return fmt.Errorf("%s: unsupported version 2 record kind %q", name, r.Kind)
	}
	return nil
}

func validateCitations(r record, ids map[string]record) error {
	if r.Claim == nil {
		return nil
	}
	seen := map[citation]bool{}
	for _, c := range r.Claim.Citations {
		if ids[c.Source].Kind != "source" {
			return fmt.Errorf("%s: citation target %q must be a source at this revision", r.ID, c.Source)
		}
		if c.Relation != "supported_by" && c.Relation != "challenged_by" {
			return fmt.Errorf("%s: unknown citation relation %q", r.ID, c.Relation)
		}
		if strings.TrimSpace(c.Locator) == "" {
			return fmt.Errorf("%s: missing locator for %s", r.ID, c.Source)
		}
		if seen[c] {
			return fmt.Errorf("%s: duplicate citation to %s at %s", r.ID, c.Source, c.Locator)
		}
		seen[c] = true
	}
	return nil
}

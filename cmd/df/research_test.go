package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestResearchSnapshot(t *testing.T) {
	example, err := filepath.Abs("../../examples/research/.design")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	gitOK := func(args ...string) {
		t.Helper()
		if _, err := git(args...); err != nil {
			t.Fatal(err)
		}
	}
	commit := func() {
		t.Helper()
		gitOK("add", ".design")
		gitOK("-c", "user.name=Fixture", "-c", "user.email=test@example.invalid", "commit", "-m", "research records")
	}
	gitOK("init", "-b", "main")
	if err := os.CopyFS(".design", os.DirFS(example)); err != nil {
		t.Fatal(err)
	}
	commit()
	root, err := resolve("HEAD", "commit")
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"context", root, "decision-provision", "2", "16384"}
	packet, err := run(args)
	if err != nil {
		t.Fatal(err)
	}
	var g graphResult
	if err := json.Unmarshal(packet, &g); err != nil {
		t.Fatal(err)
	}
	if len(g.Nodes) != 3 || len(g.Edges) != 3 {
		t.Fatalf("lost records or parallel citations: %+v", g)
	}
	incoming, err := queryGraph(root, "source-build-guide", "incoming", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(incoming.Nodes) != 2 || len(incoming.Edges) != 2 || incoming.Edges[0].Type != "challenged_by" || incoming.Edges[1].Type != "supported_by" || incoming.Edges[0].Locator == incoming.Edges[1].Locator {
		t.Fatalf("incorrect incoming evidence: %+v", incoming)
	}
	if err := os.Remove(".design/source-build-guide.json"); err != nil {
		t.Fatal(err)
	}
	commit()
	if _, err := run([]string{"validate", "HEAD"}); err == nil {
		t.Fatal("accepted missing source")
	}
	old, err := run(args)
	if err != nil || !bytes.Equal(old, packet) {
		t.Fatalf("changed historical packet: %v", err)
	}
}

func TestClaimValidation(t *testing.T) {
	ids := map[string]record{"source-x": {Kind: "source"}}
	c := citation{"source-x", "supported_by", "section 1"}
	r := record{Version: 2, ID: "claim-x", Kind: "claim", Text: "Statement", Claim: &researchClaim{Basis: "reported", Rationale: "Reviewed procedure"}}
	if err := validateRecord("claim.json", r); err == nil {
		t.Fatal("accepted unsourced claim without gap")
	}
	r.Claim.Gap = "Awaiting primary evidence."
	if err := validateRecord("claim.json", r); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range [][]citation{{c, c}, {{"source-x", "supported_by", "  "}}, {{"source-x", "unknown", "section 1"}}} {
		r.Claim.Citations = invalid
		if err := validateCitations(r, ids); err == nil {
			t.Fatalf("accepted invalid citation: %+v", invalid)
		}
	}
}

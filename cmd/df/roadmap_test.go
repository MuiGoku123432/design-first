package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestRoadmapPhaseLifecycle(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	fixtureGit(t, "init", "-q", "-b", "main")
	fixtureGit(t, "config", "user.name", "Fixture")
	fixtureGit(t, "config", "user.email", "test@example.invalid")
	put := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	jsonBytes := func(v any) []byte {
		t.Helper()
		b, err := encode(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	rev := func() string {
		t.Helper()
		s, err := resolve("HEAD", "commit")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	commit := func() { t.Helper(); fixtureGit(t, "add", ".design"); fixtureGit(t, "commit", "-qm", "record evidence") }
	put("VISION.md", []byte("Read a world exactly. Compare two checkpoints."))
	fixtureGit(t, "add", "VISION.md")
	fixtureGit(t, "commit", "-qm", "vision")
	patch := extensionOutput(t, "project", "ingest", "HEAD", "VISION.md")
	if _, err := command(patch, "git", "apply", "--index"); err != nil {
		t.Fatal(err)
	}
	commit()
	snap, err := readSnapshot(rev())
	if err != nil {
		t.Fatal(err)
	}
	var vision string
	for _, r := range snap.records {
		if r.Kind == "source" {
			vision = r.ID
		}
	}
	const id = "roadmap-world"
	args := []string{"compose", "HEAD", vision, id}
	plan := plannerReply{Revision: rev(), ID: id, Vision: vision, Title: "World explorer", Phases: []roadmapPhase{
		{ID: "reader", Outcome: "Read the manifest", VisionQuote: "Read a world exactly.", Research: []roadmapQuestion{{Question: "How do we verify coordinates?"}}, Deliverables: []string{"Reader"}, Checks: []string{"Known probe matches"}},
		{ID: "compare", Outcome: "Compare manifests", VisionQuote: "Compare two checkpoints.", DependsOn: []string{"reader"}, Research: []roadmapQuestion{{Question: "Can we align two snapshots?"}}, Deliverables: []string{"Comparison"}, Checks: []string{"Fixed camera"}},
	}}
	draft := func(p plannerReply) ([]byte, error) { return roadmapCommand(args, bytes.NewReader(jsonBytes(p))) }
	output, err := draft(plan)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"quote", "order", "duplicate", "stale", "empty"} {
		var changed plannerReply
		if err := json.Unmarshal(jsonBytes(plan), &changed); err != nil {
			t.Fatal(err)
		}
		switch bad {
		case "quote":
			changed.Phases[0].VisionQuote = "not in the vision"
		case "order":
			changed.Phases[0].DependsOn = []string{"compare"}
		case "duplicate":
			changed.Phases[1].ID = "reader"
		case "stale":
			changed.Revision = "HEAD"
		case "empty":
			changed.Phases[0].Checks = nil
		}
		if out, err := draft(changed); err == nil || len(out) > 0 {
			t.Fatal("accepted invalid plan", bad)
		}
	}
	if runtime.GOOS != "windows" {
		prog := filepath.Join(dir, "fixture-planner")
		body := "#!/bin/sh\ncat >/dev/null\ncat <<'REPLY'\n" + string(jsonBytes(plan)) + "REPLY\n"
		if err := os.WriteFile(prog, []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
		if got := extensionOutput(t, "roadmap", "plan", "HEAD", vision, id, prog); !bytes.Equal(got, output) {
			t.Fatal("adapter and interactive authoring disagree")
		}
	}
	fixtureGit(t, "switch", "-qc", "proposal")
	put(".design/"+id+".json", output)
	commit()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	research := extensionOutput(t, "roadmap", "research", "HEAD", id, "reader")
	db, err := openPanel()
	if err != nil {
		t.Fatal(err)
	}
	_, err = startPanel(db, "reader-round", bytes.NewReader(research))
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	var report struct{ Phases []phaseStatus }
	status := func() {
		t.Helper()
		if err := json.Unmarshal(extensionOutput(t, "roadmap", "status", "HEAD", id), &report); err != nil {
			t.Fatal(err)
		}
	}
	var editable plannerReply
	if err := decode(extensionOutput(t, "roadmap", "revise", "HEAD", id), &editable); err != nil || editable.Revision != rev() || editable.Title != plan.Title || editable.Vision != vision {
		t.Fatalf("revision template: %+v %v", editable, err)
	}
	status()
	if report.Phases[0].State != "open" || !strings.Contains(strings.Join(report.Phases[1].Blockers, " "), "await delivery") {
		t.Fatal(report)
	}
	add := func(r record) { put(".design/"+r.ID+".json", jsonBytes(r)) }
	for i, p := range plan.Phases {
		c := "claim-" + p.ID
		decision := "decision-" + p.ID
		add(record{Version: 2, Kind: "claim", ID: c, Text: "Fixture research result", Claim: &researchClaim{Basis: "reported", Rationale: "Fixture measurement", Citations: []citation{{Source: vision, Relation: "supported_by", Locator: "fixture section"}}}})
		add(record{Version: 1, Kind: "decision", ID: decision, Text: "Design selected", Refs: []string{c}})
		plan.Phases[i].Research[0].Findings = []string{c}
		plan.Phases[i].Decision = decision
	}
	commit()
	savePlan := func() {
		t.Helper()
		plan.Revision = rev()
		out, err := draft(plan)
		if err != nil {
			t.Fatal(err)
		}
		put(".design/"+id+".json", out)
		commit()
	}
	savePlan()
	status()
	if report.Phases[0].State != "ready_for_review" || report.Phases[1].State != "open" {
		t.Fatal(report)
	}
	add(record{Version: 1, Kind: "evidence", ID: "evidence-probe", Text: "Known probe matched"})
	add(record{Version: 1, Kind: "decision", ID: "decision-reader-delivery", Text: "Accept delivery", Refs: []string{"decision-reader", "evidence-probe"}})
	commit()
	plan.Phases[0].Delivery = "decision-reader-delivery"
	savePlan()
	status()
	if report.Phases[1].State != "open" {
		t.Fatal("dependency advanced without evidence for its acceptance checks")
	}
	plan.Phases[0].Results = []roadmapResult{{Check: "Known probe matches", Evidence: "evidence-probe"}}
	savePlan()
	status()
	if report.Phases[0].State != "delivery_recorded" || report.Phases[1].State != "ready_for_review" {
		t.Fatal(report)
	}
	key := filepath.Join(dir, "test-key")
	trust := filepath.Join(dir, "policy.json")
	manifestPath := filepath.Join(dir, "approval")
	if _, err := command(nil, "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key); err != nil {
		t.Fatal(err)
	}
	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	put("signers", append([]byte("reviewer "), pub...))
	put(trust, jsonBytes(policy{Project: "fixture", Package: id + "/compare", Author: "author", Reviewer: "reviewer", AllowedSigners: "signers"}))
	put(manifestPath, extensionOutput(t, "review", "main", "proposal", trust))
	if _, err := command(nil, "ssh-keygen", "-Y", "sign", "-f", key, "-n", namespace, manifestPath); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, "switch", "-q", "main")
	fixtureGit(t, "merge", "--no-ff", "-qm", "approved phase", "proposal")
	cmd := []string{"roadmap", "implement", rev(), "main", trust, manifestPath + ".sig", id, "compare"}
	receipt := extensionOutput(t, cmd...)
	if !bytes.Contains(receipt, []byte("Fixed camera")) || !bytes.Contains(receipt, []byte("claim-compare")) {
		t.Fatal("missing implementation obligations or evidence")
	}
	bad := slices.Clone(cmd)
	bad[7] = "reader"
	if out, err := run(bad); err == nil || len(out) > 0 {
		t.Fatal("phase approval reused for a sibling")
	}
	bad = slices.Clone(cmd)
	bad[5] += ".missing"
	if out, err := run(bad); err == nil || len(out) > 0 {
		t.Fatal("accepted missing signature")
	}
	add(record{Version: 1, Kind: "evidence", ID: "evidence-probe", Text: "Probe result changed"})
	commit()
	if out, err := run(cmd); err == nil || len(out) > 0 {
		t.Fatal("handed off a stale phase")
	}
}

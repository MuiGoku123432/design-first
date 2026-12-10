package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/MuiGoku123432/design-first/sdk"
)

func sampleLock(t *testing.T) string {
	t.Helper()
	path, err := filepath.Abs("../../examples/extensions/design.lock")
	if err != nil {
		t.Fatal(err)
	}
	return path
}
func extensionOutput(t *testing.T, args ...string) []byte {
	t.Helper()
	data, err := run(args)
	if err != nil {
		t.Fatalf("%v: %v", args, err)
	}
	return data
}

func TestExtensionLockRejectsInvalidPackages(t *testing.T) {
	path := sampleLock(t)
	source, err := os.ReadFile(filepath.Join(filepath.Dir(path), "build-guides.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		modify func(*sdk.Package, *sdk.Pin)
		tamper bool
	}{
		{"tampered", func(*sdk.Package, *sdk.Pin) {}, true},
		{"package version", func(p *sdk.Package, _ *sdk.Pin) { p.Version = "1.1.0" }, false},
		{"SDK version", func(p *sdk.Package, _ *sdk.Pin) { p.SDK = "2.0.0" }, false},
		{"harness version", func(p *sdk.Package, _ *sdk.Pin) { p.Harness = "2.0.0" }, false},
		{"excess permission", func(p *sdk.Package, pin *sdk.Pin) { p.Scopes = append(p.Scopes, "shell"); pin.Grants = p.Scopes }, false},
		{"lock grant", func(_ *sdk.Package, pin *sdk.Pin) { pin.Grants = nil }, false},
		{"path escape", func(_ *sdk.Package, pin *sdk.Pin) { pin.ID = "../escape" }, false},
		{"unknown capability", func(p *sdk.Package, _ *sdk.Pin) { p.Capability = "network.fetch" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			var p sdk.Package
			if err := decode(source, &p); err != nil {
				t.Fatal(err)
			}
			pin := sdk.Pin{ID: p.ID, Version: p.Version, Grants: slices.Clone(p.Scopes)}
			tc.modify(&p, &pin)
			data, _ := encode(p)
			pin.SHA256 = fmt.Sprintf("%x", sha256.Sum256(data))
			if tc.tamper {
				data = append(data, ' ')
			}
			lock, _ := encode(sdk.Lock{Format: 1, Harness: sdk.Harness, SDK: sdk.Version, Extensions: []sdk.Pin{pin}})
			if err := os.WriteFile(filepath.Join(dir, "design.lock"), lock, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "build-guides.json"), data, 0600); err != nil {
				t.Fatal(err)
			}
			if out, err := run([]string{"extension", "verify", filepath.Join(dir, "design.lock")}); err == nil || len(out) != 0 {
				t.Fatalf("accepted %s", tc.name)
			}
		})
	}
}

func TestCatalogToResearchProject(t *testing.T) {
	lock := sampleLock(t)
	fixture, err := filepath.Abs("../../examples/research/.design")
	if err != nil {
		t.Fatal(err)
	}
	extensionOutput(t, "extension", "verify", lock)
	data := extensionOutput(t, "extension", "provide", lock, "build-guides", "BUILD")
	var provided struct {
		Extension sdk.Pin  `json:"extension"`
		Sources   []record `json:"sources"`
	}
	if err := decode(data, &provided); err != nil || len(provided.Sources) != 1 {
		t.Fatalf("%s: %v", data, err)
	}
	t.Chdir(t.TempDir())
	fixtureGit(t, "init", "-q", "-b", "main")
	if err := os.Mkdir(".design", 0700); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"decision-provision", "claim-offline"} {
		data, err := os.ReadFile(filepath.Join(fixture, id+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(".design", id+".json"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	source := provided.Sources[0]
	encoded, _ := encode(source)
	if err := os.WriteFile(filepath.Join(".design", source.ID+".json"), encoded, 0600); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, "add", ".design")
	fixtureGit(t, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "add recorded catalog source")
	extensionOutput(t, "validate", "HEAD")
	hits := extensionOutput(t, "retrieve", "revision", "HEAD", "decision-provision", "all", source.ID)
	var results retrievalResult
	if err := decode(hits, &results); err != nil || len(results.Hits) != 1 || results.Hits[0].ID != source.ID {
		t.Fatalf("provider citation: %s %v", hits, err)
	}
	if out, err := run([]string{"extension", "handoff", lock, "build-guides", "HEAD", "main", "policy", "sig", source.ID}); err == nil || len(out) != 0 {
		t.Fatal("catalog accepted handoff")
	}
}

func testDeliveryAdapter(t *testing.T, lock, merge, policyPath, signature string) {
	t.Helper()
	args := []string{"extension", "handoff", lock, "work-plan", merge, "main", policyPath, signature, "decision-offline"}
	var plan executionPlan
	if err := decode(extensionOutput(t, args...), &plan); err != nil || plan.Merge != merge || len(plan.Checks) != 1 || len(plan.Tasks) != 1 || len(plan.Dependencies) == 0 {
		t.Fatalf("execution plan: %+v %v", plan, err)
	}
	args[1] = "assess"
	assess := func(status string) {
		t.Helper()
		var receipt struct {
			Plan   executionPlan
			Status string
			Checks []deliveryCheck
		}
		if err := decode(extensionOutput(t, args...), &receipt); err != nil || len(receipt.Checks) != 1 || receipt.Checks[0].Status != status || (receipt.Status == "passed") != (status == "passed") {
			t.Fatalf("receipt: %+v %v", receipt, err)
		}
	}
	assess("missing")
	if err := os.Mkdir("delivery", 0700); err != nil {
		t.Fatal(err)
	}
	for _, v := range []struct{ text, status string }{{"unfinished\n", "mismatch"}, {"offline provisioning verified\n", "passed"}} {
		if err := os.WriteFile("delivery/offline.txt", []byte(v.text), 0600); err != nil {
			t.Fatal(err)
		}
		fixtureGit(t, "add", "delivery")
		fixtureGit(t, "commit", "-qm", "stub implementation result")
		assess(v.status)
	}
	args[7] = signature + ".missing"
	if out, err := run(args); err == nil || len(out) != 0 {
		t.Fatal("unsigned execution adapter request accepted")
	}
}

func TestMigrateLegacyEvidence(t *testing.T) {
	fixture, err := filepath.Abs("../../examples/offline/.design")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	fixtureGit(t, "init", "-q", "-b", "main")
	fixtureGit(t, "config", "user.name", "Fixture")
	fixtureGit(t, "config", "user.email", "test@example.invalid")
	if err := os.CopyFS(".design", os.DirFS(fixture)); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, "add", ".design")
	fixtureGit(t, "commit", "-qm", "legacy record set")
	old, err := resolve("HEAD", "commit")
	if err != nil {
		t.Fatal(err)
	}
	before := extensionOutput(t, "validate", old)
	patch := extensionOutput(t, "migrate", "evidence", "HEAD")
	if len(patch) == 0 || !bytes.Equal(patch, extensionOutput(t, "migrate", "evidence", old)) {
		t.Fatal("nondeterministic or empty migration")
	}
	if status, err := git("status", "--porcelain"); err != nil || len(status) != 0 {
		t.Fatalf("preview dirtied checkout: %s %v", status, err)
	}
	if _, err := command(patch, "git", "apply", "--index"); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, "commit", "-qm", "upgrade evidence")
	if !bytes.Equal(before, extensionOutput(t, "validate", old)) {
		t.Fatal("legacy history changed")
	}
	if patch := extensionOutput(t, "migrate", "evidence", "HEAD"); len(patch) != 0 {
		t.Fatal("retry produced more changes")
	}
	data := extensionOutput(t, "validate", "HEAD")
	var records []record
	if err := json.Unmarshal(data, &records); err != nil {
		t.Fatal(err)
	}
	var evidence, source record
	for _, r := range records {
		if r.Kind == "evidence" {
			evidence = r
		}
		if r.Kind == "source" {
			source = r
		}
	}
	if source.Source == nil || source.Source.Identifier != "git:"+old+":.design/evidence-fixture.json" || !slices.Contains(evidence.Refs, source.ID) {
		t.Fatal("missing provenance or original evidence link")
	}
	// An existing, unlinked source in the deterministic destination requires a human decision.
	fixtureGit(t, "checkout", old, "--", ".design/evidence-fixture.json")
	fixtureGit(t, "commit", "-qm", "conflicting source")
	if out, err := run([]string{"migrate", "evidence", "HEAD"}); err == nil || !strings.Contains(err.Error(), "collision") || len(out) > 0 {
		t.Fatalf("partial or missing collision error: %v", err)
	}
}

func TestDeliveryReceiptCoverage(t *testing.T) {
	t.Chdir(t.TempDir())
	fixtureGit(t, "init", "-q", "-b", "main")
	if err := os.WriteFile("artifact.txt", []byte("fixed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("artifact.txt", "link.txt"); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	fixtureGit(t, "add", ".")
	fixtureGit(t, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "delivery")
	rev, err := resolve("HEAD", "commit")
	if err != nil {
		t.Fatal(err)
	}
	// Even the correct object ID cannot turn a symlink into a delivered regular file.
	link, err := git("rev-parse", "HEAD:link.txt")
	if err != nil {
		t.Fatal(err)
	}
	plan := executionPlan{Revision: rev, Checks: []extensionRecord{{ID: "requirement-file"}, {ID: "requirement-other"}}}
	data, err := assessDelivery(plan, []sdk.FileCheck{{Requirement: "requirement-file", Path: "link.txt", Blob: strings.TrimSpace(string(link))}})
	if err != nil {
		t.Fatal(err)
	}
	var receipt struct {
		Plan   executionPlan
		Status string
		Checks []deliveryCheck
	}
	if err := decode(data, &receipt); err != nil || receipt.Status != "incomplete" || len(receipt.Checks) != 2 || receipt.Checks[0].Status != "mismatch" || receipt.Checks[1].Status != "uncovered" {
		t.Fatalf("%s: %v", data, err)
	}
}

func TestLockChecksSiblingBeforeDispatch(t *testing.T) {
	source := filepath.Dir(sampleLock(t))
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(source)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "work-plan.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := run([]string{"extension", "provide", filepath.Join(dir, "design.lock"), "build-guides", "Build"}); err == nil || len(out) != 0 {
		t.Fatal("dispatched before checking every locked package")
	}
}

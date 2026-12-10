package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/MuiGoku123432/design-first/sdk"
)

// Exercise a separately packaged provider and adapter through the same CLI
// available to a project. The implementation agent is a deterministic stub.
func TestTerrainExtensionLifecycle(t *testing.T) {
	root := t.TempDir()
	lockPath := filepath.Join(root, "design.lock")
	put := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(name, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	asJSON := func(v any) []byte {
		t.Helper()
		data, err := encode(v)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	tiles := []byte("2 3 2\n3 5 3\n2 3 2\n")
	repo := filepath.Join(root, "terrain")
	if err := os.Mkdir(repo, 0700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(repo)
	fixtureGit(t, "init", "-q", "-b", "main")
	fixtureGit(t, "config", "user.name", "Terrain fixture")
	fixtureGit(t, "config", "user.email", "terrain@example.invalid")
	hash, err := command(tiles, "git", "hash-object", "--stdin")
	if err != nil {
		t.Fatal(err)
	}
	provider := sdk.Package{ID: "terrain-catalog", Version: "1.0.0", Harness: sdk.Harness, SDK: sdk.Version, Capability: sdk.Catalog, Scopes: []string{"catalog.read"}, Catalog: []sdk.Source{{ID: "source-grid", Text: "Recorded 3 by 3 terrain reference grid", Identifier: "urn:fixture:terrain:grid:v1", Retrieved: "2026-12-09"}}}
	adapter := sdk.Package{ID: "terrain-export", Version: "1.0.0", Harness: sdk.Harness, SDK: sdk.Version, Capability: sdk.Handoff, Scopes: []string{"handoff.read", "delivery.blob-id"}, Checks: []sdk.FileCheck{{Requirement: "requirement-grid", Path: "tile.txt", Blob: string(bytes.TrimSpace(hash))}}}
	lock := sdk.Lock{Format: 1, Harness: sdk.Harness, SDK: sdk.Version}
	pin := func(p sdk.Package) sdk.Pin {
		data := asJSON(p)
		put(filepath.Join(root, p.ID+".json"), data)
		return sdk.Pin{ID: p.ID, Version: p.Version, SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), Grants: p.Scopes}
	}
	lock.Extensions = []sdk.Pin{pin(provider), pin(adapter)}
	put(lockPath, asJSON(lock))
	extensionOutput(t, "extension", "verify", lockPath)
	// A reviewed package upgrade needs both its version and its new digest.
	provider.Version = "1.1.0"
	provider.Catalog[0].Text = "Recorded deterministic 3 by 3 terrain reference grid"
	upgrade := pin(provider)
	if _, err := run([]string{"extension", "provide", lockPath, provider.ID, "grid"}); err == nil {
		t.Fatal("unlocked provider upgrade accepted")
	}
	lock.Extensions[0] = upgrade
	put(lockPath, asJSON(lock))
	var result struct {
		Extension sdk.Pin
		Sources   []record
	}
	if err := decode(extensionOutput(t, "extension", "provide", lockPath, provider.ID, "grid"), &result); err != nil || len(result.Sources) != 1 || result.Extension.SHA256 != upgrade.SHA256 {
		t.Fatalf("upgrade: %+v %v", result, err)
	}
	if err := os.Mkdir(".design", 0700); err != nil {
		t.Fatal(err)
	}
	put(".design/requirement-grid.json", asJSON(record{Version: 1, ID: "requirement-grid", Kind: "requirement", Text: "Deliver the exact reference height grid at tile.txt"}))
	fixtureGit(t, "add", ".design")
	fixtureGit(t, "commit", "-qm", "terrain requirement")
	fixtureGit(t, "switch", "-qc", "proposal")
	put(".design/source-grid.json", asJSON(result.Sources[0]))
	put(".design/decision-grid.json", asJSON(record{Version: 1, ID: "decision-grid", Kind: "decision", Text: "Use the recorded height grid for the reference tile", Refs: []string{"requirement-grid", "source-grid"}}))
	fixtureGit(t, "add", ".design")
	fixtureGit(t, "commit", "-qm", "terrain proposal")
	key := filepath.Join(root, "key")
	trust := filepath.Join(root, "trust.json")
	approval := filepath.Join(root, "candidate.json")
	if _, err := command(nil, "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key); err != nil {
		t.Fatal(err)
	}
	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	put(filepath.Join(root, "signers"), append([]byte("reviewer "), pub...))
	put(trust, asJSON(policy{Project: "terrain", Package: "reference", Author: "author", Reviewer: "reviewer", AllowedSigners: "signers"}))
	put(approval, extensionOutput(t, "review", "main", "proposal", trust))
	if _, err := command(nil, "ssh-keygen", "-Y", "sign", "-f", key, "-n", namespace, approval); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, "switch", "-q", "main")
	fixtureGit(t, "merge", "--no-ff", "-qm", "approved terrain baseline", "proposal")
	merge, err := resolve("HEAD", "commit")
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"extension", "handoff", lockPath, adapter.ID, merge, "main", trust, approval + ".sig", "decision-grid"}
	var plan executionPlan
	if err := decode(extensionOutput(t, args...), &plan); err != nil || len(plan.Tasks) != 1 || len(plan.Checks) != 1 || plan.Checks[0].ID != "requirement-grid" {
		t.Fatalf("stub input: %+v %v", plan, err)
	}
	put("tile.txt", tiles)
	fixtureGit(t, "add", "tile.txt")
	fixtureGit(t, "commit", "-qm", "deliver reference tile")
	args[1] = "assess"
	receipt := extensionOutput(t, args...)
	var actual struct {
		Plan   executionPlan
		Status string
		Checks []deliveryCheck
	}
	if err := decode(receipt, &actual); err != nil || actual.Status != "passed" || len(actual.Checks) != 1 || actual.Checks[0].Actual != adapter.Checks[0].Blob {
		t.Fatalf("stub output: %s %v", receipt, err)
	}
	clone := filepath.Join(root, "clone")
	fixtureGit(t, "clone", "--no-local", "-q", repo, clone)
	t.Chdir(clone)
	if !bytes.Equal(receipt, extensionOutput(t, args...)) {
		t.Fatal("clean clone changed the delivery receipt")
	}
}

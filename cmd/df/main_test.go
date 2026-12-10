package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApprovalFromFreshClone(t *testing.T) {
	extensionLock := sampleLock(t)
	example, err := filepath.Abs("../../examples/offline/.design")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	source := filepath.Join(root, "source")
	if err := os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(source)
	mustRun := func(name string, args ...string) {
		t.Helper()
		if _, err := command(nil, name, args...); err != nil {
			t.Fatal(err)
		}
	}
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(name, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	mustRun("git", "init", "-b", "main")
	mustRun("git", "config", "user.name", "Fixture")
	mustRun("git", "config", "user.email", "fixture@example.invalid")
	if err := os.Mkdir(".design", 0700); err != nil {
		t.Fatal(err)
	}
	copyRecords := func(names ...string) {
		t.Helper()
		for _, name := range names {
			data, err := os.ReadFile(filepath.Join(example, name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			write(filepath.Join(".design", name+".json"), data)
		}
	}
	copyRecords("requirement-offline", "proposal-v1", "review-v1")
	mustRun("git", "add", ".design")
	mustRun("git", "commit", "-m", "record first review")
	mustRun("git", "switch", "-c", "proposal")
	copyRecords("evidence-fixture", "proposal-v2", "review-v2", "decision-offline")
	mustRun("git", "add", ".design")
	mustRun("git", "commit", "-m", "record revised proposal and second review")
	if _, err := run([]string{"graph", "main", "decision-offline", "outgoing"}); err == nil {
		t.Fatal("proposal branch's decision leaked into main")
	}
	graphBytes, err := run([]string{"graph", "proposal", "decision-offline", "outgoing"})
	if err != nil {
		t.Fatal(err)
	}
	packetArgs := []string{"context", "proposal", "decision-offline", "2", "16384"}
	packet, err := run(packetArgs)
	if err != nil {
		t.Fatal(err)
	}
	proposalSHA, err := resolve("proposal", "commit")
	if err != nil || !bytes.Contains(packet, []byte(proposalSHA+":.design/decision-offline.json")) {
		t.Fatalf("missing pinned source: %v", err)
	}
	if partial, err := run([]string{"context", "proposal", "decision-offline", "2", "32"}); err == nil || len(partial) != 0 {
		t.Fatal("over-budget context returned a partial packet")
	}
	var graph graphResult
	if err := decode(graphBytes, &graph); err != nil {
		t.Fatal(err)
	}
	if len(graph.Nodes) != 7 || len(graph.Edges) != 11 {
		t.Fatalf("unexpected graph size: %d nodes, %d edges", len(graph.Nodes), len(graph.Edges))
	}
	incoming, err := queryGraph("proposal", "requirement-offline", "incoming", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(incoming.Nodes) != 4 || len(incoming.Edges) != 3 {
		t.Fatalf("expected only direct incoming references, got %+v", incoming)
	}
	key := filepath.Join(root, "key")
	mustRun("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key)
	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	signers := filepath.Join(root, "signers")
	write(signers, append([]byte("reviewer "), pub...))
	policyPath := filepath.Join(root, "trust.json")
	policyBytes, err := encode(policy{Project: "fixture", Package: "offline", Author: "author", Reviewer: "reviewer", AllowedSigners: filepath.Base(signers)})
	if err != nil {
		t.Fatal(err)
	}
	write(policyPath, policyBytes)
	reviewBytes, err := run([]string{"review", "main", "proposal", policyPath})
	if err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(root, "candidate.json")
	write(manifestPath, reviewBytes)
	args := []string{"handoff", "main", "proposal", policyPath, manifestPath + ".sig"}
	if _, err := run(args); err == nil {
		t.Fatal("missing approval accepted")
	}
	mustRun("ssh-keygen", "-Y", "sign", "-f", key, "-n", namespace, manifestPath)
	expected, err := run(args)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	t.Run("durable review", func(t *testing.T) { testDurableReview(t, policyPath, manifestPath+".sig") })
	clone := filepath.Join(root, "clone")
	mustRun("git", "clone", "--no-local", "-b", "main", source, clone)
	t.Chdir(clone)
	packetArgs[1] = "origin/proposal"
	clonePacket, err := run(packetArgs)
	if err != nil || !bytes.Equal(packet, clonePacket) {
		t.Fatalf("fresh clone context differed: %v", err)
	}
	clonedGraph, err := run([]string{"graph", "origin/proposal", "decision-offline", "outgoing"})
	if err != nil || !bytes.Equal(graphBytes, clonedGraph) {
		t.Fatalf("fresh clone graph differed: %v", err)
	}
	args[2] = "origin/proposal"
	got, err := run(args)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, expected) {
		t.Fatal("fresh clone export differed")
	}
	if _, err := run([]string{"workflow", "start", "offline", "main", "origin/proposal"}); err != nil {
		t.Fatal(err)
	}
	if _, err := run([]string{"workflow", "submit", "offline", "1", policyPath}); err != nil {
		t.Fatal(err)
	}
	mustRun("git", "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "advance base")
	if _, err := run(args); err == nil {
		t.Fatal("stale approval accepted")
	}
	if _, err := run([]string{"workflow", "finish", "offline", "2", policyPath, manifestPath + ".sig"}); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("expected stale workflow submission, got %v", err)
	}

	t.Chdir(source)
	mustRun("git", "switch", "main")
	mustRun("git", "merge", "--no-ff", "-m", "integrate approved design", "proposal")
	integrated, err := resolve("HEAD", "commit")
	if err != nil {
		t.Fatal(err)
	}
	check := []string{"check-merge", integrated + "^1", "proposal", integrated, policyPath, manifestPath + ".sig"}
	if _, err := run(check); err != nil {
		t.Fatal(err)
	}
	check[1] = "proposal"
	if _, err := run(check); err == nil {
		t.Fatal("accepted a candidate for the wrong target")
	}
	baselineArgs := []string{"baseline", integrated, "main", policyPath, manifestPath + ".sig"}
	approvedQuery := []string{"retrieve", "approved", integrated, "main", policyPath, manifestPath + ".sig", "decision-offline", "all", "requirement-offline"}
	found, err := run(approvedQuery)
	if err != nil {
		t.Fatal(err)
	}
	var hits retrievalResult
	if err := decode(found, &hits); err != nil || hits.Project != "fixture" || hits.Visibility != "approved" || hits.Revision != integrated || len(hits.Hits) != 1 || hits.Hits[0].ID != "requirement-offline" {
		t.Fatalf("approved search: %s %v", found, err)
	}
	badSignature := append([]string(nil), approvedQuery...)
	badSignature[5] = manifestPath + ".missing"
	if out, err := run(badSignature); err == nil || len(out) != 0 {
		t.Fatalf("unverified retrieval: %s %v", out, err)
	}
	testDeliveryAdapter(t, extensionLock, integrated, policyPath, manifestPath+".sig")
	landed, err := run(baselineArgs)
	if err != nil || !bytes.Equal(landed, expected) {
		t.Fatalf("integrated baseline changed the handoff: %v", err)
	}
	mustRun("git", "commit", "--allow-empty", "-m", "unrelated target update")
	if _, err := run(baselineArgs); err != nil {
		t.Fatalf("unrelated commit invalidated the baseline: %v", err)
	}
	write(".design/requirement-offline.json", []byte(`{"version":1,"id":"requirement-offline","kind":"requirement","text":"Changed requirement"}`))
	mustRun("git", "commit", "-am", "change approved content")
	if _, err := run(baselineArgs); err == nil || !strings.Contains(err.Error(), "changed since approval") {
		t.Fatalf("expected stale baseline error, got %v", err)
	}
	if out, err := run(approvedQuery); err == nil || len(out) != 0 {
		t.Fatalf("stale approved retrieval: %s %v", out, err)
	}
	if out, err := run([]string{"extension", "handoff", extensionLock, "work-plan", integrated, "main", policyPath, manifestPath + ".sig", "decision-offline"}); err == nil || len(out) != 0 {
		t.Fatal("stale adapter handoff accepted")
	}
	baselineArgs[2] = integrated
	if _, err := run(baselineArgs); err != nil {
		t.Fatalf("historical baseline no longer verifies: %v", err)
	}

	write(".design/interface-api.json", []byte(`{"version":1,"id":"interface-api","kind":"interface","text":"API version 1","provides":"api-v1"}`))
	mustRun("git", "add", ".design")
	mustRun("git", "commit", "-m", "declare initial API")
	mustRun("git", "switch", "-c", "consumer")
	write(".design/interface-client.json", []byte(`{"version":1,"id":"interface-client","kind":"interface","text":"Client for version 1","requires":"api-v1","refs":["interface-api"]}`))
	mustRun("git", "add", ".design")
	mustRun("git", "commit", "-m", "add API client")
	if _, err := run([]string{"review", "main", "consumer", policyPath}); err != nil {
		t.Fatalf("compatible candidate was rejected: %v", err)
	}
	mustRun("git", "switch", "main")
	write(".design/interface-api.json", []byte(`{"version":1,"id":"interface-api","kind":"interface","text":"API version 2","provides":"api-v2"}`))
	mustRun("git", "commit", "-am", "upgrade API")
	mustRun("git", "merge-tree", "--write-tree", "main", "consumer")
	if _, err := run([]string{"review", "main", "consumer", policyPath}); err == nil || !strings.Contains(err.Error(), "incompatible interface") {
		t.Fatalf("expected clean Git merge to fail interface validation, got %v", err)
	}
}

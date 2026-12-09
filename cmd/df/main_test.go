package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestApprovalFromFreshClone(t *testing.T) {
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
	mustRun("git", "commit", "--allow-empty", "-m", "base")
	mustRun("git", "switch", "-c", "proposal")
	if err := os.Mkdir(".design", 0700); err != nil {
		t.Fatal(err)
	}
	write(".design/proposal-local.json", []byte(`{"version":1,"id":"proposal-local","kind":"proposal","text":"Work offline"}`))
	mustRun("git", "add", ".design")
	mustRun("git", "commit", "-m", "propose local workflow")
	key := filepath.Join(root, "key")
	mustRun("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key)
	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	signers := filepath.Join(root, "signers")
	write(signers, append([]byte("reviewer "), pub...))
	policyPath := filepath.Join(root, "trust.json")
	policyBytes, err := encode(policy{"fixture", "offline", "author", "reviewer", signers})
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
	clone := filepath.Join(root, "clone")
	mustRun("git", "clone", "--no-local", "-b", "main", source, clone)
	t.Chdir(clone)
	args[2] = "origin/proposal"
	got, err := run(args)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, expected) {
		t.Fatal("fresh clone export differed")
	}
	mustRun("git", "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "advance base")
	if _, err := run(args); err == nil {
		t.Fatal("stale approval accepted")
	}
}

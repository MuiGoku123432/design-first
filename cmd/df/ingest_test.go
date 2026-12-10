package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectIngestLifecycle(t *testing.T) {
	repo := t.TempDir()
	t.Chdir(repo)
	fixtureGit(t, "init", "-q", "-b", "main")
	fixtureGit(t, "config", "user.name", "Engineer")
	fixtureGit(t, "config", "user.email", "test@example.invalid")
	put := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	commit := func() { t.Helper(); fixtureGit(t, "add", "."); fixtureGit(t, "commit", "-qm", "snapshot") }
	put("README.md", "# Stable seed\nAll consumers share the seed.\n")
	put("logic.go", "package generator\n")
	commit()
	rev, err := resolve("HEAD", "commit")
	if err != nil {
		t.Fatal(err)
	}
	put("README.md", "uncommitted README")
	put("VISION.md", "local-only vision")
	patch := extensionOutput(t, "project", "ingest", "HEAD")
	if bytes.Contains(patch, []byte("uncommitted")) || bytes.Contains(patch, []byte("local-only")) || !bytes.Contains(patch, []byte("All consumers share the seed.")) {
		t.Fatalf("ingest did not read only selected revision")
	}
	if _, err := os.Stat(".design"); !os.IsNotExist(err) {
		t.Fatal("preview modified repository")
	}
	apply := func(p []byte) {
		t.Helper()
		if _, err := command(p, "git", "apply", "--index"); err != nil {
			t.Fatal(err)
		}
	}
	apply(patch)
	fixtureGit(t, "commit", "-qm", "import documents")
	if len(extensionOutput(t, "project", "ingest", "HEAD")) != 0 {
		t.Fatal("identical input produced a patch")
	}
	out := extensionOutput(t, "retrieve", "revision", "HEAD", projectRoot, "all", "Stable seed")
	var result retrievalResult
	if err := decode(out, &result); err != nil || len(result.Hits) != 1 || result.Hits[0].Body == "" {
		t.Fatalf("missing imported source: %s %v", out, err)
	}
	src := result.Hits[0]
	body, err := git("show", src.Body)
	if err != nil || !bytes.Contains(body, []byte("All consumers")) {
		t.Fatal("missing pinned source body")
	}
	r, err := git("show", src.Source)
	if err != nil || !bytes.Contains(r, []byte("git:"+rev+":README.md")) {
		t.Fatal("missing original Git source")
	}
	first, err := resolve("HEAD", "commit")
	if err != nil {
		t.Fatal(err)
	}
	put("README.md", "# New direction\n")
	commit()
	patch = extensionOutput(t, "project", "ingest", "HEAD", "README.md", "logic.go")
	apply(patch)
	fixtureGit(t, "commit", "-qm", "refresh selection")
	var current retrievalResult
	oldHits := extensionOutput(t, "retrieve", "revision", "HEAD", projectRoot, "all", "Stable seed")
	if err := decode(oldHits, &current); err != nil || len(current.Hits) != 0 {
		t.Fatalf("obsolete source reachable: %s", oldHits)
	}
	if !bytes.Contains(extensionOutput(t, "retrieve", "revision", first, projectRoot, "all", "Stable seed"), []byte(src.ID)) {
		t.Fatal("lost original graph")
	}
	clone := filepath.Join(t.TempDir(), "clone")
	fixtureGit(t, "clone", "--no-local", "-q", repo, clone)
	t.Chdir(clone)
	if p := extensionOutput(t, "project", "ingest", "HEAD", "logic.go", "README.md"); len(p) != 0 {
		t.Fatal("clone differed")
	}
	for _, file := range []string{"missing", "../README.md", ".design/subsystem-project.json", "*"} {
		if data, err := run([]string{"project", "ingest", "HEAD", "README.md", file}); err == nil || len(data) != 0 {
			t.Fatalf("partial preview for %q", file)
		}
	}
}

func TestIngestRejectsBinaryAndConflictingRoot(t *testing.T) {
	t.Chdir(t.TempDir())
	fixtureGit(t, "init", "-q", "-b", "main")
	fixtureGit(t, "config", "user.name", "Test")
	fixtureGit(t, "config", "user.email", "test@example.invalid")
	if err := os.WriteFile("bin", []byte{0, 1, 2}, 0600); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, "add", "bin")
	fixtureGit(t, "commit", "-qm", "binary")
	if data, err := run([]string{"project", "ingest", "HEAD", "bin"}); err == nil || len(data) > 0 {
		t.Fatal("binary content accepted")
	}
	if err := os.Mkdir(".design", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".design/custom.json", []byte(`{"version":1,"id":"subsystem-project","kind":"subsystem","text":"Handwritten project"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("README.md", []byte("Scope"), 0600); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, "add", ".")
	fixtureGit(t, "commit", "-qm", "existing project")
	if data, err := run([]string{"project", "ingest", "HEAD"}); err == nil || !strings.Contains(err.Error(), "conflicts") || len(data) > 0 {
		t.Fatalf("expected collision, got %s %v", data, err)
	}
}

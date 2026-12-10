package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestBatchBlobFraming(t *testing.T) {
	const oid = "0123456789abcdef0123456789abcdef01234567"
	bodies := [][]byte{nil, bytes.Repeat([]byte("line\r\n\x00"), 16384), []byte("no final newline")}
	var stream bytes.Buffer
	for _, body := range bodies {
		fmt.Fprintf(&stream, "%s blob %d\n", oid, len(body))
		stream.Write(body)
		stream.WriteByte('\n')
	}
	reader := bufio.NewReader(&stream)
	for _, want := range bodies {
		got, err := readBatchBlob(reader, oid)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("blob length %d: got %d bytes, err %v", len(want), len(got), err)
		}
	}
	for name, response := range map[string]string{
		"missing": oid + " missing\n", "wrong object": "other blob 0\n\n", "wrong type": oid + " tree 0\n\n",
		"invalid size": oid + " blob x\n", "negative size": oid + " blob -1\n", "short body": oid + " blob 3\nab",
		"missing separator": oid + " blob 2\nab", "wrong separator": oid + " blob 2\nabx", "incomplete header": oid + " blob",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := readBatchBlob(bufio.NewReader(strings.NewReader(response)), oid); err == nil {
				t.Fatal("invalid frame accepted")
			}
		})
	}
}

func TestSnapshotBatchPreservesManifest(t *testing.T) {
	initResearchFixture(t)
	original := ".design/first paragraph.md"
	if runtime.GOOS != "windows" {
		original = ".design/first\tparagraph\ncontinued.md"
	}
	const second = ".design/second.md"
	// Include pipes' worth of arbitrary UTF-8 Markdown bytes, duplicate blob IDs, and an empty blob.
	body := bytes.Repeat([]byte("paragraph\x00\r\n"), 65536)
	for name, b := range map[string][]byte{original: body, second: body, ".design/empty.md": nil} {
		if err := os.WriteFile(name, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	fixtureGit(t, "add", ".design")
	fixtureGit(t, "commit", "-qm", "add Markdown fixtures")
	revision := fixtureGit(t, "rev-parse", "HEAD")
	// Build the legacy manifest independently using individual object reads and Git tree order.
	entries, err := git("ls-tree", "--full-tree", "-r", "-z", revision, "--", ".design")
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.New()
	paths := map[string]string{}
	for _, line := range bytes.Split(bytes.TrimSuffix(entries, []byte{0}), []byte{0}) {
		meta, name, ok := strings.Cut(string(line), "\t")
		if !ok {
			t.Fatal("missing tree path")
		}
		fields := strings.Fields(meta)
		oid := fields[2]
		data, err := git("cat-file", "blob", oid)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(hash, "%d:%s %s %x\n", len(name), name, fields[0], sha256.Sum256(data))
		paths[name] = oid
	}
	fixtureGit(t, "replace", paths[original], paths[".design/empty.md"])
	snap, err := readSnapshot(revision)
	if err != nil {
		t.Fatal(err)
	}
	if snap.digest != fmt.Sprintf("%x", hash.Sum(nil)) || len(snap.blobs) != len(paths) {
		t.Fatalf("snapshot changed: %s (%d files)", snap.digest, len(snap.blobs))
	}
	for path, oid := range paths {
		if snap.blobs[path] != oid {
			t.Fatalf("wrong object for %q", path)
		}
	}
	// Reject the first record while later payloads can still fill stdout.
	if err = os.WriteFile(".design/00-invalid.json", []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, "add", ".design")
	fixtureGit(t, "commit", "-qm", "invalid early record")
	if _, err := readSnapshot("HEAD"); err == nil || !strings.Contains(err.Error(), "00-invalid.json") {
		t.Fatalf("lost validation error: %v", err)
	}
}

func TestSnapshotUsesOneBatchAndChecksExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell Git wrapper")
	}
	initResearchFixture(t)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv("DF_TEST_REAL_GIT", real)
	t.Setenv("DF_TEST_BATCH_LOG", filepath.Join(dir, "calls"))
	script := `#!/bin/sh
if [ "$2" = cat-file ]; then
  printf '%s\n' "$*" >> "$DF_TEST_BATCH_LOG"
  "$DF_TEST_REAL_GIT" "$@" || exit $?
  if [ "$DF_TEST_GIT_FAILURE" = 1 ]; then
    echo "fixture Git failure" >&2
    exit 1
  fi
  exit 0
fi
exec "$DF_TEST_REAL_GIT" "$@"
`
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("DF_TEST_GIT_FAILURE", "")
	if _, err := readSnapshot("HEAD"); err != nil {
		t.Fatal(err)
	}
	calls, err := os.ReadFile(filepath.Join(dir, "calls"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(calls)), "\n")
	if len(lines) != 1 || !slices.Contains(strings.Fields(lines[0]), "--batch") {
		t.Fatalf("expected one batch request, got %s", calls)
	}
	t.Setenv("DF_TEST_GIT_FAILURE", "1")
	if _, err := readSnapshot("HEAD"); err == nil || !strings.Contains(err.Error(), "fixture Git failure") {
		t.Fatalf("lost Git exit status or stderr: %v", err)
	}
}

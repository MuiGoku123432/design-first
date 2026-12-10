package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// migrateEvidence emits a single reviewable patch. All staging happens outside
// the checkout, so a failed conversion cannot partially upgrade a project.
func migrateEvidence(ref string) ([]byte, error) {
	rev, err := resolve(ref, "commit")
	if err != nil {
		return nil, err
	}
	snap, err := readSnapshot(rev)
	if err != nil {
		return nil, err
	}
	stamp, err := git("show", "-s", "--format=%cI", rev)
	if err != nil {
		return nil, err
	}
	observed, err := time.Parse(time.RFC3339, strings.TrimSpace(string(stamp)))
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "df-migrate-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	write := func(side, name string, data []byte) error {
		dest := filepath.Join(dir, side, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			return err
		}
		return os.WriteFile(dest, data, 0600)
	}
	byID := map[string]record{}
	for _, r := range snap.records {
		byID[r.ID] = r
	}
	changed := false
	for _, r := range snap.records {
		if r.Kind != "evidence" || r.Version != 1 {
			continue
		}
		id := fmt.Sprintf("source-legacy-%x", sha256.Sum256([]byte(r.ID)))
		sourcePath := ".design/" + id + ".json"
		if existing, ok := byID[id]; ok {
			if existing.Kind == "source" && snap.paths[id] == sourcePath && slices.Contains(r.Refs, id) {
				continue
			}
			return nil, fmt.Errorf("migration source ID collision for %s", r.ID)
		}
		if _, ok := snap.blobs[sourcePath]; ok {
			return nil, fmt.Errorf("migration path already exists: %s", sourcePath)
		}
		path := snap.paths[r.ID]
		old, err := git("cat-file", "blob", snap.blobs[path])
		if err != nil {
			return nil, err
		}
		source := record{Version: 2, ID: id, Kind: "source", Text: r.Text, Source: &researchSource{Identifier: "git:" + rev + ":" + path, Retrieved: observed.UTC().Format(time.DateOnly)}}
		r.Refs = append(slices.Clone(r.Refs), id)
		updated, err := encode(r)
		if err != nil {
			return nil, err
		}
		added, err := encode(source)
		if err != nil {
			return nil, err
		}
		if err := write("a", path, old); err != nil {
			return nil, err
		}
		if err := write("b", path, updated); err != nil {
			return nil, err
		}
		if err := write("b", sourcePath, added); err != nil {
			return nil, err
		}
		changed = true
	}
	if !changed {
		return []byte{}, nil
	}
	return reviewPatch(dir)
}

func reviewPatch(dir string) ([]byte, error) {
	cmd := exec.Command("git", "-c", "core.quotePath=true", "diff", "--no-index", "--no-ext-diff", "--no-textconv", "--no-color", "--no-renames", "--no-prefix", "--binary", "--", "a", "b")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_COUNT=0", "GIT_ATTR_NOSYSTEM=1")
	out, err := cmd.Output()
	var status *exec.ExitError
	if errors.As(err, &status) && status.ExitCode() == 1 && len(out) > 0 {
		return out, nil
	}
	if err == nil {
		return nil, fmt.Errorf("expected a nonempty patch")
	}
	return nil, fmt.Errorf("generating review patch: %w", err)
}

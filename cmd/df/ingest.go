package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const projectRoot = "subsystem-project"
const projectSummary = "Project files selected for design review"

type projectImport struct {
	dir, revision, date string
	snapshot            snapshot
	records             map[string]record
	bytes               int
}

func ingestProject(args []string) ([]byte, error) {
	rev, err := resolve(args[0], "commit")
	if err != nil {
		return nil, err
	}
	paths := slices.Clone(args[1:])
	defaults := len(paths) == 0
	if defaults {
		paths = []string{"README.md", "README.rst", "README", "DESIGN.md", "VISION.md", "ARCHITECTURE.md", "go.mod", "Cargo.toml", "package.json", "pyproject.toml"}
	}
	if len(paths) > 64 {
		return nil, fmt.Errorf("select at most 64 files per ingest")
	}
	slices.Sort(paths)
	paths = slices.Compact(paths)
	existing, err := git("ls-tree", "--full-tree", rev, "--", ".design")
	if err != nil {
		return nil, err
	}
	job := projectImport{revision: rev, records: map[string]record{}}
	if len(existing) > 0 {
		job.snapshot, err = readSnapshot(rev)
		if err != nil {
			return nil, err
		}
		for _, r := range job.snapshot.records {
			job.records[r.ID] = r
		}
	}
	stamp, err := git("show", "-s", "--format=%cs", rev)
	if err != nil {
		return nil, err
	}
	job.date = strings.TrimSpace(string(stamp))
	job.dir, err = os.MkdirTemp("", "df-ingest-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(job.dir)
	for _, side := range []string{"a", "b"} {
		if err := os.MkdirAll(filepath.Join(job.dir, side, ".design"), 0700); err != nil {
			return nil, err
		}
	}
	refs := []string{}
	for _, name := range paths {
		id, err := job.stageFile(name, defaults)
		if err != nil {
			return nil, err
		}
		if id != "" {
			refs = append(refs, id)
		}
	}
	if len(refs) == 0 {
		return nil, fmt.Errorf("no default project documents or manifests found at %s; pass repository-relative file paths", rev)
	}
	return job.rootPatch(refs)
}

func (j *projectImport) stageFile(name string, optional bool) (string, error) {
	if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\x00\t\n\r\\") || name == ".design" || strings.HasPrefix(name, ".design/") {
		return "", fmt.Errorf("expected a literal project file outside .design: %q", name)
	}
	entry, err := git("--literal-pathspecs", "ls-tree", "--full-tree", "-l", "-z", j.revision, "--", name)
	if err != nil {
		return "", err
	}
	if optional && len(entry) == 0 {
		return "", nil
	}
	meta, found, ok := strings.Cut(strings.TrimSuffix(string(entry), "\x00"), "\t")
	fields := strings.Fields(meta)
	if !ok || found != name || len(fields) != 4 || (fields[0] != "100644" && fields[0] != "100755") || fields[1] != "blob" {
		return "", fmt.Errorf("%s: expected a committed regular file at %s", name, j.revision)
	}
	size, err := strconv.Atoi(fields[3])
	if err != nil || size < 0 || size > 1<<20 || j.bytes+size > 4<<20 {
		return "", fmt.Errorf("ingest exceeds 1 MiB per file or 4 MiB per selection at %s", name)
	}
	j.bytes += size
	oid := fields[2]
	data, err := git("cat-file", "blob", oid)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "", fmt.Errorf("%s: expected UTF-8 text", name)
	}
	id := fmt.Sprintf("source-project-%x", sha256.Sum256([]byte(name+"\x00"+oid)))
	path := ".design/" + id + ".json"
	item := record{Version: 2, ID: id, Kind: "source", Text: projectFileSummary(name, data), Body: ".design/" + id + ".md", Source: &researchSource{Identifier: "git:" + j.revision + ":" + name, Retrieved: j.date}}
	if prev, ok := j.records[id]; ok {
		return id, j.checkPriorSource(name, oid, path, item, prev)
	}
	if j.snapshot.blobs[path] != "" || j.snapshot.blobs[item.Body] != "" {
		return "", fmt.Errorf("import destination already occupied: %s", id)
	}
	source, err := encode(item)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(j.dir, "b", path), source, 0600); err != nil {
		return "", err
	}
	return id, os.WriteFile(filepath.Join(j.dir, "b", item.Body), data, 0600)
}

func projectFileSummary(name string, data []byte) string {
	for line := range strings.Lines(string(data)) {
		heading := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#"))
		if heading != "" {
			excerpt := []rune(heading)
			if len(excerpt) > 160 {
				heading = string(excerpt[:160]) + "…"
			}
			return name + " — " + heading
		}
	}
	return name
}

// Reuse the original observation across unrelated commits; reject edits to an
// imported source instead of silently adopting new content or outgoing edges.
func (j *projectImport) checkPriorSource(name, oid, path string, expected, prev record) error {
	if prev.Source == nil || j.snapshot.paths[prev.ID] != path || j.snapshot.blobs[expected.Body] != oid {
		return fmt.Errorf("conflicting imported source %s", prev.ID)
	}
	expected.Source = prev.Source
	if !reflect.DeepEqual(prev, expected) {
		return fmt.Errorf("conflicting imported source %s", prev.ID)
	}
	origin, locator, ok := strings.Cut(strings.TrimPrefix(prev.Source.Identifier, "git:"), ":")
	if !ok || !strings.HasPrefix(prev.Source.Identifier, "git:") || locator != name || (len(origin) != 40 && len(origin) != 64) || strings.Trim(origin, "0123456789abcdef") != "" {
		return fmt.Errorf("conflicting source locator for %s", name)
	}
	pinned, err := git("rev-parse", "--verify", "--end-of-options", origin+":"+name)
	if err != nil || strings.TrimSpace(string(pinned)) != oid {
		return fmt.Errorf("cannot verify imported source %s at %s", name, origin)
	}
	return nil
}

func (j *projectImport) rootPatch(refs []string) ([]byte, error) {
	rootPath := ".design/" + projectRoot + ".json"
	root := record{Version: 1, ID: projectRoot, Kind: "subsystem", Text: projectSummary, Refs: refs}
	before, found := j.records[projectRoot]
	if found {
		expected := root
		expected.Refs = before.Refs
		if j.snapshot.paths[projectRoot] != rootPath || !reflect.DeepEqual(before, expected) {
			return nil, fmt.Errorf("ingest root conflicts with %s", projectRoot)
		}
		for _, id := range before.Refs {
			if !strings.HasPrefix(id, "source-project-") {
				return nil, fmt.Errorf("ingest root contains a manually added reference %s", id)
			}
		}
		if slices.Equal(before.Refs, refs) {
			return []byte{}, nil
		}
		old, err := git("cat-file", "blob", j.snapshot.blobs[rootPath])
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(j.dir, "a", rootPath), old, 0600); err != nil {
			return nil, err
		}
	} else if j.snapshot.blobs[rootPath] != "" {
		return nil, fmt.Errorf("ingest root path is occupied")
	}
	data, err := encode(root)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(j.dir, "b", rootPath), data, 0600); err != nil {
		return nil, err
	}
	return reviewPatch(j.dir)
}

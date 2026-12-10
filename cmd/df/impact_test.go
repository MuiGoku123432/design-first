package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestImpactAcrossRevisions(t *testing.T) {
	initResearchFixture(t)
	gitOK := func(args ...string) {
		t.Helper()
		if _, err := git(args...); err != nil {
			t.Fatal(err)
		}
	}
	save := func(path string, v any) {
		t.Helper()
		data, err := encode(v)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(msg string) string {
		t.Helper()
		gitOK("add", "-A")
		gitOK("-c", "user.name=Impact fixture", "-c", "user.email=fixture@example.invalid", "commit", "-m", msg)
		rev, err := resolve("HEAD", "commit")
		if err != nil {
			t.Fatal(err)
		}
		return rev
	}
	scan := func(args ...string) (impactReport, []byte) {
		t.Helper()
		data, err := run(append([]string{"impact"}, args...))
		if err != nil {
			t.Fatal(err)
		}
		var report impactReport
		if err = json.Unmarshal(data, &report); err != nil {
			t.Fatal(err)
		}
		return report, data
	}
	const sourceID = "source-build-guide"
	const sourcePath = ".design/source-build-guide.json"
	const body = ".design/guide.md"
	src, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	var r record
	if err = json.Unmarshal(src, &r); err != nil {
		t.Fatal(err)
	}
	r.Body = body
	save(sourcePath, r)
	setBody := func(text string) {
		t.Helper()
		if err := os.WriteFile(body, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	setBody("First edition")
	sub := record{Version: 1, Kind: "subsystem", ID: "subsystem-build", Text: "Build system", Refs: []string{"decision-provision", "subsystem-product"}}
	save(".design/build.json", sub)
	save(".design/product.json", record{Version: 1, Kind: "subsystem", ID: "subsystem-product", Text: "Product", Refs: []string{"subsystem-build"}})
	base := commit("link nested subsystems and source body")
	setBody("Second edition")
	head := commit("revise only the linked Markdown")
	report, output := scan(base, head, sourceID)
	if report.Base != base || report.Head != head || len(report.Changes) != 1 {
		t.Fatalf("bad revisions or changes: %s", output)
	}
	c := report.Changes[0]
	if c.Status != "modified" || c.Before.Blob != c.After.Blob || c.Before.BodyBlob == c.After.BodyBlob {
		t.Fatalf("wrong body comparison: %+v", c)
	}
	want := []string{"claim-offline", "decision-provision", "subsystem-build", "subsystem-product"}
	for _, affected := range [][]affectedRecord{report.BaseAffected, report.HeadAffected} {
		if len(affected) != len(want) {
			t.Fatalf("wrong impact: %v", affected)
		}
		for i, a := range affected {
			if a.ID != want[i] || a.Distance != i+1 || a.ChangedID != sourceID {
				t.Fatalf("wrong witness: %+v", a)
			}
		}
		first := affected[0].Via
		if len(first) != 2 || first[0].Type != "challenged_by" || first[1].Type != "supported_by" || first[0].Locator == "" || first[1].Locator == "" {
			t.Fatalf("lost citations: %+v", first)
		}
	}
	gitOK("switch", "-c", "alternative", base)
	sub.Refs = []string{"subsystem-product"}
	save(".design/build.json", sub)
	gitOK("mv", sourcePath, ".design/relocated.json")
	alternate := commit("move source and disconnect build subsystem")
	moved, _ := scan(base, alternate, sourceID)
	if len(moved.Changes) != 1 || moved.Changes[0].Status != "modified" || moved.Changes[0].Before.Blob != moved.Changes[0].After.Blob || moved.Changes[0].Before.BodyBlob != moved.Changes[0].After.BodyBlob {
		t.Fatal("a path-only move should be visible", moved)
	}
	split, _ := scan(head, alternate, sourceID)
	if split.Changes[0].After.Path != ".design/relocated.json" || len(split.BaseAffected) != 4 || len(split.HeadAffected) != 2 {
		t.Fatalf("branch leakage: %+v", split)
	}
	unchanged, _ := scan(head, head, sourceID)
	if len(unchanged.Changes) != 0 || len(unchanged.HeadAffected) != 0 {
		t.Fatal(unchanged)
	}
	if _, err := run([]string{"impact", head, base, "absent"}); err == nil {
		t.Fatal("unknown filter accepted")
	}
	complete, _ := scan(head, alternate)
	if len(complete.Changes) != 2 || complete.Changes[1].ID != "subsystem-build" {
		t.Fatalf("wrong multi-root diff: %+v", complete.Changes)
	}
	clone := filepath.Join(t.TempDir(), "clone")
	gitOK("clone", "--no-local", ".", clone)
	t.Chdir(clone)
	setBody("Uncommitted draft")
	_, rebuilt := scan(base, head, sourceID)
	if !slices.Equal(output, rebuilt) {
		t.Fatal("fresh clone or dirty checkout changed pinned report")
	}
	// Removing every record must still report the old versions. The reverse comparison adds them.
	gitOK("rm", "-rf", ".design")
	empty := commit("retire design")
	removed, _ := scan(alternate, empty, sourceID)
	if removed.Changes[0].Status != "removed" || removed.Changes[0].After != nil || len(removed.HeadAffected) != 0 || len(removed.BaseAffected) != 2 {
		t.Fatal(removed)
	}
	added, _ := scan(empty, alternate, sourceID)
	if added.Changes[0].Status != "added" || added.Changes[0].Before != nil || len(added.HeadAffected) != 2 {
		t.Fatal(added)
	}
}

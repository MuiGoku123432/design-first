package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

type contextCase struct {
	Name, Revision, Root string
	Depth                int
	IDs                  []string
	Edges                []graphEdge
}

type impactCase struct {
	Name, Base, Head, Focus, Status string
	// Each side's witness is a chain, nearest dependent first.
	Before, After []string
}

type graphCorpus struct {
	Version    int
	Thresholds struct {
		Precision, Recall float64
		RevisionLeaks     int `json:"revision_leaks"`
		RebuildMismatches int `json:"rebuild_mismatches"`
	}
	Revisions []struct {
		Name, Parent string
		Records      []record
	}
	Contexts []contextCase
	Impacts  []impactCase
}

type corpusRevision struct {
	sha     string
	records map[string]record
}

type evalFixture struct {
	corpus    graphCorpus
	revisions map[string]corpusRevision
	repo      string
}

func fixtureGit(t testing.TB, args ...string) string {
	t.Helper()
	data, err := git(args...)
	if err != nil {
		t.Fatal(err)
	}
	return string(bytes.TrimSpace(data))
}

func makeEvalFixture(t testing.TB) evalFixture {
	t.Helper()
	data, err := os.ReadFile("../../evaluations/graph/v1.json")
	if err != nil {
		t.Fatal(err)
	}
	f := evalFixture{repo: t.TempDir(), revisions: map[string]corpusRevision{}}
	if err := decode(data, &f.corpus); err != nil {
		t.Fatal(err)
	}
	c := f.corpus
	if c.Version != 1 || len(c.Contexts) == 0 || len(c.Impacts) == 0 || c.Thresholds.Precision != 1 || c.Thresholds.Recall != 1 {
		t.Fatal("unexpected v1 evaluation contract")
	}
	t.Chdir(f.repo)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, role := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+role+"_NAME", "Design First fixture")
		t.Setenv("GIT_"+role+"_EMAIL", "fixture@example.invalid")
		t.Setenv("GIT_"+role+"_DATE", "2026-12-01T00:00:00Z")
	}
	for i, rev := range c.Revisions {
		expected := map[string]record{}
		if i == 0 {
			fixtureGit(t, "init", "-q", "--object-format=sha1", "-b", rev.Name)
			if err := os.Mkdir(".design", 0700); err != nil {
				t.Fatal(err)
			}
		} else {
			parent, ok := f.revisions[rev.Parent]
			if !ok {
				t.Fatalf("unknown fixture parent %s", rev.Parent)
			}
			fixtureGit(t, "switch", "-c", rev.Name, parent.sha)
			expected = maps.Clone(parent.records)
		}
		for _, r := range rev.Records {
			b, err := encode(r)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(".design", r.ID+".json"), b, 0600); err != nil {
				t.Fatal(err)
			}
			expected[r.ID] = r
		}
		fixtureGit(t, "add", ".design")
		fixtureGit(t, "commit", "-qm", rev.Name)
		f.revisions[rev.Name] = corpusRevision{fixtureGit(t, "rev-parse", "HEAD"), expected}
	}
	return f
}

func (f evalFixture) clone(t testing.TB) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "clone")
	fixtureGit(t, "clone", "--quiet", "--no-local", f.repo, dst)
	return dst
}

// Counts are micro-averaged over answers. Duplicate results are false positives.
type answerCounts struct{ tp, fp, fn int }

func scoreSet[T comparable](actual, expected []T) answerCounts {
	remaining := map[T]bool{}
	for _, want := range expected {
		remaining[want] = true
	}
	var s answerCounts
	for _, got := range actual {
		if remaining[got] {
			s.tp++
			delete(remaining, got)
		} else {
			s.fp++
		}
	}
	s.fn = len(remaining)
	return s
}

func (s *answerCounts) add(v answerCounts) { s.tp += v.tp; s.fp += v.fp; s.fn += v.fn }
func ratio(n, d int) float64 {
	if d == 0 {
		return 1
	}
	return float64(n) / float64(d)
}

type evaluation struct {
	nodes, edges, citations, impact answerCounts
	leaks, rebuilds                 int
}

func (e *evaluation) count(t *testing.T, label string, total *answerCounts, s answerCounts) {
	t.Helper()
	total.add(s)
	if s.fp != 0 || s.fn != 0 {
		t.Errorf("%s: %d unexpected, %d missing", label, s.fp, s.fn)
	}
}

func (e *evaluation) scope(t *testing.T, ok bool, detail string) {
	t.Helper()
	if !ok {
		e.leaks++
		t.Errorf("revision or provenance mismatch: %s", detail)
	}
}

func evalRun(t testing.TB, args ...string) []byte {
	t.Helper()
	data, err := run(args)
	if err != nil {
		t.Fatalf("%v: %v", args, err)
	}
	return data
}

func (e *evaluation) checkContext(t *testing.T, q contextCase, rev corpusRevision, data []byte) {
	t.Helper()
	var packet struct {
		graphResult
		Depth   int               `json:"depth"`
		Sources map[string]string `json:"sources"`
	}
	if err := json.Unmarshal(data, &packet); err != nil {
		t.Fatal(err)
	}
	e.scope(t, packet.Revision == rev.sha, q.Name+" commit")
	if packet.Root != q.Root || packet.Depth != q.Depth {
		t.Errorf("%s: incorrect root or depth", q.Name)
	}
	var ids []string
	for _, r := range packet.Nodes {
		ids = append(ids, r.ID)
		want, ok := rev.records[r.ID]
		e.scope(t, ok && reflect.DeepEqual(r, want), q.Name+" record "+r.ID)
		e.scope(t, packet.Sources[r.ID] == rev.sha+":.design/"+r.ID+".json", q.Name+" locator "+r.ID)
	}
	for id := range packet.Sources {
		e.scope(t, slices.Contains(ids, id), q.Name+" unexpected locator "+id)
	}
	e.count(t, q.Name+" retrieval", &e.nodes, scoreSet(ids, q.IDs))
	e.count(t, q.Name+" relationships and citations", &e.edges, scoreSet(packet.Edges, q.Edges))
	citations := func(edges []graphEdge) []graphEdge {
		var out []graphEdge
		for _, edge := range edges {
			if edge.Type == "supported_by" || edge.Type == "challenged_by" {
				out = append(out, edge)
			}
		}
		return out
	}
	e.count(t, q.Name+" citation accuracy", &e.citations, scoreSet(citations(packet.Edges), citations(q.Edges)))
}

func (e *evaluation) checkImpact(t *testing.T, q impactCase, f evalFixture, data []byte) {
	t.Helper()
	var report impactReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	base, head := f.revisions[q.Base], f.revisions[q.Head]
	e.scope(t, report.Base == base.sha && report.Head == head.sha, q.Name+" commits")
	if q.Status == "unchanged" {
		if len(report.Changes) != 0 {
			t.Errorf("%s: unexpected changes", q.Name)
		}
	} else if len(report.Changes) != 1 || report.Changes[0].ID != q.Focus || report.Changes[0].Status != q.Status {
		t.Errorf("%s: wrong change classification", q.Name)
	} else {
		change := report.Changes[0]
		for _, s := range []struct {
			v *impactVersion
			r corpusRevision
		}{{change.Before, base}, {change.After, head}} {
			_, ok := s.r.records[q.Focus]
			e.scope(t, ok == (s.v != nil), q.Name+" changed record visibility")
			if ok && s.v != nil {
				e.checkBlob(t, q.Name, q.Focus, s.r, *s.v)
			}
		}
	}
	for _, side := range []struct {
		rows []affectedRecord
		want []string
		rev  corpusRevision
	}{{report.BaseAffected, q.Before, base}, {report.HeadAffected, q.After, head}} {
		var ids []string
		for _, r := range side.rows {
			ids = append(ids, r.ID)
			e.checkBlob(t, q.Name, r.ID, side.rev, r.Record)
			i := slices.Index(side.want, r.ID)
			if i < 0 {
				continue
			}
			target := q.Focus
			if i > 0 {
				target = side.want[i-1]
			}
			if r.Distance != i+1 || r.ChangedID != q.Focus {
				t.Errorf("%s: wrong witness distance or origin for %s", q.Name, r.ID)
			}
			var wantEdges []graphEdge
			for _, edge := range recordEdges(side.rev.records[r.ID]) {
				if edge.To == target {
					wantEdges = append(wantEdges, edge)
				}
			}
			if s := scoreSet(r.Via, wantEdges); s.tp == 0 || s.fp != 0 || s.fn != 0 {
				t.Errorf("%s: incorrect witness edges for %s", q.Name, r.ID)
			}
		}
		e.count(t, q.Name+" impact", &e.impact, scoreSet(ids, side.want))
	}
}

func (e *evaluation) checkBlob(t *testing.T, name, id string, rev corpusRevision, v impactVersion) {
	t.Helper()
	want, ok := rev.records[id]
	path := ".design/" + id + ".json"
	e.scope(t, ok && v.Kind == want.Kind && v.Path == path, name+" affected record "+id)
	if ok {
		e.scope(t, v.Blob == fixtureGit(t, "rev-parse", rev.sha+":"+path), name+" blob "+id)
	}
}

// Run each measured answer in a new process so a cache from the first checkout
// cannot mask a rebuild or revision isolation failure in the second.
func evaluationBinary(t *testing.T) string {
	t.Helper()
	if candidate := os.Getenv("DF_EVAL_BINARY"); candidate != "" {
		path, err := filepath.Abs(candidate)
		if err != nil {
			t.Fatal(err)
		}
		return path
	}
	binary := filepath.Join(t.TempDir(), "df")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build evaluation CLI: %s: %v", out, err)
	}
	return binary
}

func TestGraphEvaluationV1(t *testing.T) {
	binary := evaluationBinary(t)
	f := makeEvalFixture(t)
	clone := f.clone(t)
	var e evaluation
	// Every query must produce identical bytes in a clean, separately cloned repository.
	query := func(name string, args ...string) []byte {
		t.Helper()
		invoke := func(dir string) []byte {
			t.Helper()
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, binary, args...)
			cmd.Dir = dir
			var diagnostic bytes.Buffer
			cmd.Stderr = &diagnostic
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("%s: %v: %s", name, err, diagnostic.String())
			}
			return out
		}
		got := invoke(f.repo)
		if !bytes.Equal(got, invoke(clone)) {
			e.rebuilds++
			t.Errorf("%s: clean rebuild differs", name)
		}
		return got
	}
	for _, q := range f.corpus.Contexts {
		rev := f.revisions[q.Revision]
		data := query(q.Name, "context", rev.sha, q.Root, fmt.Sprint(q.Depth), "65536")
		e.checkContext(t, q, rev, data)
	}
	for _, q := range f.corpus.Impacts {
		data := query(q.Name, "impact", f.revisions[q.Base].sha, f.revisions[q.Head].sha, q.Focus)
		e.checkImpact(t, q, f, data)
	}
	for _, m := range []struct {
		name    string
		answers answerCounts
	}{{"retrieved records", e.nodes}, {"typed edges with locators", e.edges}, {"citations with correct polarity and passage", e.citations}, {"affected records", e.impact}} {
		s := m.answers
		precision, recall := ratio(s.tp, s.tp+s.fp), ratio(s.tp, s.tp+s.fn)
		t.Logf("%s: TP %d FP %d FN %d; precision %.3f recall %.3f", m.name, s.tp, s.fp, s.fn, precision, recall)
		if precision < f.corpus.Thresholds.Precision || recall < f.corpus.Thresholds.Recall {
			t.Errorf("%s below threshold", m.name)
		}
	}
	t.Logf("revision leaks %d; clean rebuild mismatches %d", e.leaks, e.rebuilds)
	if e.leaks > f.corpus.Thresholds.RevisionLeaks || e.rebuilds > f.corpus.Thresholds.RebuildMismatches {
		t.Fatal("revision or rebuild gate failed")
	}
}

package main

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"testing"
)

// Test-only alternative for outgoing queries. It scans canonical records once
// per depth and builds no adjacency index. Both candidates return the full graphResult.
func scanOutgoing(snap snapshot, revision, root string, depth int) (graphResult, error) {
	result := graphResult{Revision: revision, Root: root, Edges: []graphEdge{}}
	visited := map[string]bool{root: true}
	frontier := map[string]bool{root: true}
	edges := map[graphEdge]bool{}
	for hop := 0; hop < depth && len(frontier) > 0; hop++ {
		next := map[string]bool{}
		for _, r := range snap.records {
			if !frontier[r.ID] {
				continue
			}
			for _, edge := range recordEdges(r) {
				if !edges[edge] {
					edges[edge] = true
					result.Edges = append(result.Edges, edge)
				}
				if !visited[edge.To] {
					visited[edge.To] = true
					next[edge.To] = true
				}
			}
		}
		frontier = next
	}
	// readSnapshot supplies records sorted by ID.
	for _, r := range snap.records {
		if visited[r.ID] {
			result.Nodes = append(result.Nodes, r)
		}
	}
	if len(result.Nodes) == 0 {
		return result, fmt.Errorf("unknown record %q", root)
	}
	slices.SortFunc(result.Edges, func(a, b graphEdge) int {
		return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To), cmp.Compare(a.Type, b.Type), cmp.Compare(a.Locator, b.Locator))
	})
	return result, nil
}

func TestGraphScanComparisonV1(t *testing.T) {
	f := makeEvalFixture(t)
	for _, q := range f.corpus.Contexts {
		revision := f.revisions[q.Revision].sha
		snap, err := readSnapshot(revision)
		if err != nil {
			t.Fatal(err)
		}
		candidate, err := scanOutgoing(snap, revision, q.Root, q.Depth)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, r := range candidate.Nodes {
			ids = append(ids, r.ID)
		}
		nodes, edges := scoreSet(ids, q.IDs), scoreSet(candidate.Edges, q.Edges)
		if nodes.fp+nodes.fn+edges.fp+edges.fn != 0 {
			t.Errorf("%s: reference scan differs from hand-labelled answers: nodes %+v edges %+v", q.Name, nodes, edges)
		}
		production, err := walkGraph(snap, revision, q.Root, "outgoing", q.Depth)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(candidate, production) {
			t.Errorf("%s: candidates returned different record versions, edges, or ordering", q.Name)
		}
	}
}

func BenchmarkGraphTraversal(b *testing.B) {
	f := makeEvalFixture(b)
	sha := f.revisions["offline"].sha
	small, err := readSnapshot(sha)
	if err != nil {
		b.Fatal(err)
	}
	var tree snapshot
	id := func(i int) string { return fmt.Sprintf("subsystem-%04d", i) }
	const size = 2047
	for i := 0; i < size; i++ {
		r := record{Version: 1, Kind: "subsystem", ID: id(i), Text: "Synthetic subsystem"}
		for child := 2*i + 1; child <= 2*i+2 && child < size; child++ {
			r.Refs = append(r.Refs, id(child))
		}
		tree.records = append(tree.records, r)
	}
	for _, work := range []struct {
		name  string
		s     snapshot
		root  string
		depth int
	}{{"offline", small, "decision-deploy", 2}, {"tree2047", tree, id(0), 5}} {
		baseline, err := walkGraph(work.s, sha, work.root, "outgoing", work.depth)
		if err != nil {
			b.Fatal(err)
		}
		other, err := scanOutgoing(work.s, sha, work.root, work.depth)
		if err != nil || !reflect.DeepEqual(baseline, other) {
			b.Fatal("traversals returned different answers", err)
		}
		for _, impl := range []struct {
			name string
			walk func(snapshot, string, string, int) (graphResult, error)
		}{
			{"Gonum", func(s snapshot, r, root string, d int) (graphResult, error) {
				return walkGraph(s, r, root, "outgoing", d)
			}},
			{"scan", scanOutgoing},
		} {
			b.Run(work.name+"/"+impl.name, func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if _, err := impl.walk(work.s, sha, work.root, work.depth); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func BenchmarkGraphLoadSnapshot(b *testing.B) {
	f := makeEvalFixture(b)
	revision := f.revisions["offline"].sha
	b.ReportAllocs()
	for b.Loop() {
		if _, err := readSnapshot(revision); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkGraphQueries(b *testing.B) {
	f := makeEvalFixture(b)
	offline, hosted := f.revisions["offline"].sha, f.revisions["hosted"].sha
	for _, q := range []struct {
		name string
		args []string
	}{
		{"context", []string{"context", offline, "decision-deploy", "2", "65536"}},
		{"impact", []string{"impact", offline, hosted, "source-manual"}},
	} {
		b.Run(q.name, func(b *testing.B) {
			b.ReportAllocs()
			var output int
			for b.Loop() {
				output = len(evalRun(b, q.args...))
			}
			b.ReportMetric(float64(output), "output-B/op")
		})
	}
}

package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"gonum.org/v1/gonum/graph/multi"
)

type graphEdge struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Type    string `json:"type"`
	Locator string `json:"locator,omitempty"`
}

type graphResult struct {
	Revision string      `json:"revision"`
	Root     string      `json:"root"`
	Nodes    []record    `json:"nodes"`
	Edges    []graphEdge `json:"edges"`
}

func queryGraph(ref, root, direction string, limit int) (graphResult, error) {
	revision, err := resolve(ref, "commit")
	if err != nil {
		return graphResult{}, err
	}
	snapshot, err := readSnapshot(revision)
	if err != nil {
		return graphResult{}, err
	}

	return walkGraph(snapshot, revision, root, direction, limit)
}

func recordEdges(r record) []graphEdge {
	var edges []graphEdge
	for _, ref := range r.Refs {
		edges = append(edges, graphEdge{From: r.ID, To: ref, Type: "references"})
	}
	if r.Claim != nil {
		for _, c := range r.Claim.Citations {
			edges = append(edges, graphEdge{From: r.ID, To: c.Source, Type: c.Relation, Locator: c.Locator})
		}
	}
	return edges
}

func walkGraph(snapshot snapshot, revision, root, direction string, limit int) (graphResult, error) {
	return traverseGraph(snapshot, revision, root, direction, limit, true)
}

func traverseGraph(snapshot snapshot, revision, root, direction string, limit int, includeChallenges bool) (graphResult, error) {
	result := graphResult{Root: root, Revision: revision, Edges: []graphEdge{}}
	topology := multi.NewDirectedGraph()
	nodes := make(map[string]multi.Node, len(snapshot.records))
	for index, r := range snapshot.records {
		node := multi.Node(index)
		topology.AddNode(node)
		nodes[r.ID] = node
	}
	var edges []graphEdge
	seen := make(map[graphEdge]bool)
	add := func(edge graphEdge) {
		if seen[edge] {
			return
		}
		seen[edge] = true
		topology.SetLine(multi.Line{F: nodes[edge.From], T: nodes[edge.To], UID: int64(len(edges))})
		edges = append(edges, edge)
	}
	for _, r := range snapshot.records {
		for _, edge := range recordEdges(r) {
			if !includeChallenges && edge.Type == "challenged_by" {
				continue
			}
			add(edge)
		}
	}
	if _, found := nodes[root]; !found {
		return result, fmt.Errorf("record %q does not exist at %s", root, revision)
	}

	type step struct {
		id    int64
		depth int
	}
	start := nodes[root].ID()
	queue := []step{{id: start}}
	visited := map[int64]bool{start: true}
	neighbors := topology.From
	if direction == "incoming" {
		neighbors = topology.To
	}
	for i := 0; i < len(queue); i++ {
		current := queue[i]
		result.Nodes = append(result.Nodes, snapshot.records[current.id])
		if limit >= 0 && current.depth >= limit {
			continue
		}
		nextNodes := neighbors(current.id)
		for nextNodes.Next() {
			next := nextNodes.Node().ID()
			from, to := current.id, next
			if direction == "incoming" {
				from, to = next, current.id
			}
			lines := topology.Lines(from, to)
			for lines.Next() {
				result.Edges = append(result.Edges, edges[lines.Line().ID()])
			}
			if !visited[next] {
				visited[next] = true
				queue = append(queue, step{id: next, depth: current.depth + 1})
			}
		}
	}
	slices.SortFunc(result.Nodes, func(a, b record) int {
		return strings.Compare(a.ID, b.ID)
	})
	slices.SortFunc(result.Edges, func(a, b graphEdge) int {
		return cmp.Or(strings.Compare(a.From, b.From), strings.Compare(a.To, b.To), strings.Compare(a.Type, b.Type), strings.Compare(a.Locator, b.Locator))
	})
	return result, nil
}

func runGraph(args []string) ([]byte, error) {
	direction := args[2]
	if direction != "incoming" && direction != "outgoing" {
		return nil, fmt.Errorf("graph direction must be incoming or outgoing")
	}
	limit := -1
	if len(args) == 4 {
		var err error
		limit, err = strconv.Atoi(args[3])
		if err != nil || limit < 0 {
			return nil, fmt.Errorf("graph depth must be a nonnegative integer")
		}
	}
	result, err := queryGraph(args[0], args[1], direction, limit)
	if err != nil {
		return nil, err
	}
	return encode(result)
}

// reviewContext emits one self-contained index of the selected records. Body
// references remain exact Git locators so large Markdown files can be opened
// independently without consuming the packet budget.
func reviewContext(args []string) ([]byte, error) {
	depth, err := strconv.Atoi(args[2])
	if err != nil || depth < 0 {
		return nil, fmt.Errorf("context depth must be a nonnegative integer")
	}
	budget, err := strconv.Atoi(args[3])
	if err != nil || budget <= 0 {
		return nil, fmt.Errorf("context byte budget must be positive")
	}
	revision, err := resolve(args[0], "commit")
	if err != nil {
		return nil, err
	}
	snap, err := readSnapshot(revision)
	if err != nil {
		return nil, err
	}
	graph, err := walkGraph(snap, revision, args[1], "outgoing", depth)
	if err != nil {
		return nil, err
	}
	sources := make(map[string]string, len(graph.Nodes))
	for _, node := range graph.Nodes {
		sources[node.ID] = revision + ":" + snap.paths[node.ID]
	}
	packet, err := encode(struct {
		graphResult
		Depth   int               `json:"depth"`
		Sources map[string]string `json:"sources"`
	}{graph, depth, sources})
	if err != nil {
		return nil, err
	}
	if len(packet) > budget {
		return nil, fmt.Errorf("context needs %d bytes at depth %d (budget %d); reduce depth or increase the budget", len(packet), depth, budget)
	}
	return packet, nil
}

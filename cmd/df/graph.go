package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type graphEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Type string `json:"type"`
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

func walkGraph(snapshot snapshot, revision, root, direction string, limit int) (graphResult, error) {
	result := graphResult{Root: root, Revision: revision, Edges: []graphEdge{}}
	nodes := make(map[string]record, len(snapshot.records))
	adjacent := make(map[string][]graphEdge, len(snapshot.records))
	for _, node := range snapshot.records {
		nodes[node.ID] = node
		for _, ref := range node.Refs {
			edge := graphEdge{From: node.ID, To: ref, Type: "references"}
			index := edge.From
			if direction == "incoming" {
				index = edge.To
			}
			adjacent[index] = append(adjacent[index], edge)
		}
	}
	if _, found := nodes[root]; !found {
		return result, fmt.Errorf("record %q does not exist at %s", root, revision)
	}

	type step struct {
		id    string
		depth int
	}
	queue := []step{{id: root}}
	visited := map[string]bool{root: true}
	seenEdges := map[graphEdge]bool{}
	for i := 0; i < len(queue); i++ {
		current := queue[i]
		result.Nodes = append(result.Nodes, nodes[current.id])
		if limit >= 0 && current.depth >= limit {
			continue
		}
		for _, edge := range adjacent[current.id] {
			if !seenEdges[edge] {
				result.Edges = append(result.Edges, edge)
				seenEdges[edge] = true
			}
			next := edge.To
			if direction == "incoming" {
				next = edge.From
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
		if order := strings.Compare(a.From, b.From); order != 0 {
			return order
		}
		return strings.Compare(a.To, b.To)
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

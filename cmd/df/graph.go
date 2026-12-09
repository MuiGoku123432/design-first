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
	result := graphResult{Root: root, Edges: []graphEdge{}}
	revision, err := resolve(ref, "commit")
	if err != nil {
		return result, err
	}
	result.Revision = revision
	snapshot, err := readSnapshot(revision)
	if err != nil {
		return result, err
	}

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

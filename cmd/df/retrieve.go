package main

import (
	"errors"
	"fmt"
	"strings"
)

const retrieveUsage = "usage: df retrieve revision REV ROOT all|omit-challenges QUERY | df retrieve approved MERGE TARGET TRUST.json SIGNATURE ROOT all|omit-challenges QUERY"

type retrievalHit struct {
	ID     string      `json:"id"`
	Kind   string      `json:"kind"`
	Text   string      `json:"text"`
	Source string      `json:"source"`
	Blob   string      `json:"blob"`
	Body   string      `json:"body,omitempty"`
	Links  []graphEdge `json:"links,omitempty"`
}

type retrievalResult struct {
	Revision   string         `json:"revision"`
	Project    string         `json:"project,omitempty"`
	Visibility string         `json:"visibility"`
	Root       string         `json:"root"`
	Evidence   string         `json:"evidence"`
	Hits       []retrievalHit `json:"hits"`
}

func runRetrieve(args []string) ([]byte, error) {
	var snap snapshot
	var err error
	result := retrievalResult{Hits: []retrievalHit{}}
	switch {
	case len(args) == 5 && args[0] == "revision":
		result.Revision, err = resolve(args[1], "commit")
		if err == nil {
			snap, err = readSnapshot(result.Revision)
		}
	case len(args) == 8 && args[0] == "approved":
		var baseline approvedBaseline
		baseline, err = loadApprovedBaseline(args[1], args[2], args[3], args[4])
		snap, result.Revision, result.Project = baseline.snapshot, baseline.revision, baseline.approval.Project
	default:
		return nil, errors.New(retrieveUsage)
	}
	if err != nil {
		return nil, err
	}
	result.Visibility = args[0]
	result.Root, result.Evidence = args[len(args)-3], args[len(args)-2]
	term := strings.ToLower(strings.TrimSpace(args[len(args)-1]))
	if term == "" || (result.Evidence != "all" && result.Evidence != "omit-challenges") {
		return nil, fmt.Errorf("choose all or omit-challenges and provide a nonempty search term")
	}
	// Filter links before traversal. A challenge-only source cannot enter the
	// candidate set via an excluded citation, even if its text matches exactly.
	graph, err := traverseGraph(snap, result.Revision, result.Root, "outgoing", -1, result.Evidence == "all")
	if err != nil {
		return nil, err
	}
	outgoing := map[string][]graphEdge{}
	for _, edge := range graph.Edges {
		outgoing[edge.From] = append(outgoing[edge.From], edge)
	}
	for _, r := range graph.Nodes {
		if !strings.Contains(strings.ToLower(r.ID), term) && !strings.Contains(strings.ToLower(r.Text), term) {
			continue
		}
		path := snap.paths[r.ID]
		hit := retrievalHit{ID: r.ID, Kind: r.Kind, Text: r.Text, Source: result.Revision + ":" + path, Blob: snap.blobs[path], Links: outgoing[r.ID]}
		if r.Body != "" {
			hit.Body = result.Revision + ":" + r.Body
		}
		result.Hits = append(result.Hits, hit)
	}
	return encode(result)
}

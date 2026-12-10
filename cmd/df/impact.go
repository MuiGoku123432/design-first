package main

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
)

// Paths are relative to the repository at the report's base or head commit.
type impactVersion struct {
	Kind     string `json:"kind"`
	Path     string `json:"path"`
	Blob     string `json:"blob"`
	Body     string `json:"body,omitempty"`
	BodyBlob string `json:"body_blob,omitempty"`
}

type recordChange struct {
	ID     string         `json:"id"`
	Status string         `json:"status"`
	Before *impactVersion `json:"before,omitempty"`
	After  *impactVersion `json:"after,omitempty"`
}

type affectedRecord struct {
	ID        string        `json:"id"`
	Record    impactVersion `json:"record"`
	ChangedID string        `json:"changed_id"`
	Distance  int           `json:"distance"`
	Via       []graphEdge   `json:"via"`
}

type impactReport struct {
	Base         string           `json:"base"`
	Head         string           `json:"head"`
	Changes      []recordChange   `json:"changes"`
	BaseAffected []affectedRecord `json:"base_affected"`
	HeadAffected []affectedRecord `json:"head_affected"`
}

type impactIndex struct {
	records  map[string]impactVersion
	incoming map[string][]graphEdge
}

func indexImpact(rev string) (impactIndex, error) {
	var index impactIndex
	// A project can gain its first design record or retire its last one.
	tree, err := git("ls-tree", "--full-tree", rev, "--", ".design")
	if err != nil || len(tree) == 0 {
		return index, err
	}
	snap, err := readSnapshot(rev)
	if err != nil {
		return index, err
	}
	index.records = make(map[string]impactVersion, len(snap.records))
	index.incoming = make(map[string][]graphEdge)
	for _, r := range snap.records {
		path := snap.paths[r.ID]
		index.records[r.ID] = impactVersion{r.Kind, path, snap.blobs[path], r.Body, snap.blobs[r.Body]}
		for _, edge := range recordEdges(r) {
			index.incoming[edge.To] = append(index.incoming[edge.To], edge)
		}
	}
	for id, edges := range index.incoming {
		slices.SortFunc(edges, func(a, b graphEdge) int {
			return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.Type, b.Type), cmp.Compare(a.Locator, b.Locator))
		})
		index.incoming[id] = slices.Compact(edges)
	}
	return index, nil
}

func changedRecords(before, after impactIndex, filter string) ([]recordChange, error) {
	ids := map[string]bool{}
	if filter != "" {
		if before.records[filter].Path == "" && after.records[filter].Path == "" {
			return nil, fmt.Errorf("record %q is absent from both revisions", filter)
		}
		ids[filter] = true
	} else {
		for id := range before.records {
			ids[id] = true
		}
		for id := range after.records {
			ids[id] = true
		}
	}
	changes := []recordChange{}
	for _, id := range slices.Sorted(maps.Keys(ids)) {
		old, was := before.records[id]
		current, is := after.records[id]
		if old == current {
			continue
		}
		change := recordChange{ID: id, Status: "modified"}
		if was {
			change.Before = &old
		} else {
			change.Status = "added"
		}
		if is {
			change.After = &current
		} else {
			change.Status = "removed"
		}
		changes = append(changes, change)
	}
	return changes, nil
}

// One shortest witness per dependent keeps diamond-shaped dependency graphs compact.
// Keep all parallel citations on its chosen link, including contrary evidence.
func (index impactIndex) affected(changes []recordChange) []affectedRecord {
	result := []affectedRecord{}
	type step struct {
		id, root string
		distance int
	}
	var queue []step
	visited := map[string]bool{}
	for _, c := range changes {
		if _, ok := index.records[c.ID]; ok {
			queue = append(queue, step{c.ID, c.ID, 0})
			visited[c.ID] = true
		}
	}
	for i := 0; i < len(queue); i++ {
		current := queue[i]
		edges := index.incoming[current.id]
		for len(edges) > 0 {
			dependent := edges[0].From
			end := 1
			for end < len(edges) && edges[end].From == dependent {
				end++
			}
			if !visited[dependent] {
				visited[dependent] = true
				distance := current.distance + 1
				queue = append(queue, step{dependent, current.root, distance})
				result = append(result, affectedRecord{dependent, index.records[dependent], current.root, distance, edges[:end]})
			}
			edges = edges[end:]
		}
	}
	return result
}

func runImpact(args []string) ([]byte, error) {
	if len(args) != 2 && (len(args) != 3 || args[2] == "") {
		return nil, fmt.Errorf("usage: df impact BASE HEAD [RECORD]")
	}
	base, err := resolve(args[0], "commit")
	if err != nil {
		return nil, err
	}
	head, err := resolve(args[1], "commit")
	if err != nil {
		return nil, err
	}
	before, err := indexImpact(base)
	if err != nil {
		return nil, fmt.Errorf("base %s: %w", base, err)
	}
	after := before
	if head != base {
		after, err = indexImpact(head)
		if err != nil {
			return nil, fmt.Errorf("head %s: %w", head, err)
		}
	}
	var filter string
	if len(args) == 3 {
		filter = args[2]
	}
	changes, err := changedRecords(before, after, filter)
	if err != nil {
		return nil, err
	}
	return encode(impactReport{base, head, changes, before.affected(changes), after.affected(changes)})
}

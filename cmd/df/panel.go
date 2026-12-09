package main

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

type panelPlan struct {
	Revision   string   `json:"revision"`
	Root       string   `json:"root"`
	Criteria   string   `json:"criteria"`
	Reviewers  []string `json:"reviewers"`
	Depth      int      `json:"depth"`
	MaxBytes   int      `json:"max_bytes"`
	MaxSources int      `json:"max_sources"`
	Minutes    int      `json:"minutes"`
}

type panelBrief struct {
	Criteria string            `json:"criteria"`
	Context  json.RawMessage   `json:"context"`
	Bodies   map[string]string `json:"bodies,omitempty"`
}

type finding struct {
	Record string `json:"record"`
	Text   string `json:"text"`
}

type panelReview struct {
	Brief    string    `json:"brief_sha256"`
	Outcome  string    `json:"outcome"`
	Findings []finding `json:"findings"`
}

func limitedInput(r io.Reader, limit int) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, fmt.Errorf("input exceeds %d bytes", limit)
	}
	return data, nil
}

func openPanel() (*sql.DB, error) {
	db, err := openWorkflow()
	if err != nil {
		return nil, err
	}
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS panels_v1 (
		id TEXT PRIMARY KEY, plan BLOB NOT NULL, brief BLOB NOT NULL, digest TEXT NOT NULL, deadline INTEGER NOT NULL);
		CREATE TABLE IF NOT EXISTS panel_dispatch_v1(panel TEXT, reviewer TEXT, state TEXT NOT NULL, PRIMARY KEY(panel,reviewer));
		CREATE TABLE IF NOT EXISTS panel_reviews_v1 (
		panel TEXT NOT NULL, reviewer TEXT NOT NULL, result BLOB NOT NULL, PRIMARY KEY(panel,reviewer));`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func (p panelPlan) validate() error {
	if strings.TrimSpace(p.Criteria) == "" || p.Depth < 0 || p.MaxBytes < 1 || p.MaxBytes > 1<<20 || p.Minutes < 1 || p.Minutes > 1440 || p.MaxSources < 0 {
		return fmt.Errorf("set criteria, depth >= 0, max_sources >= 0, max_bytes 1..1048576, and minutes 1..1440")
	}
	if len(p.Reviewers) < 2 || len(p.Reviewers) > 8 {
		return fmt.Errorf("assign 2 to 8 reviewers")
	}
	for i, name := range p.Reviewers {
		if strings.TrimSpace(name) != name || name == "" || slices.Contains(p.Reviewers[:i], name) {
			return fmt.Errorf("reviewer names must be nonempty and distinct")
		}
	}
	return nil
}

func startPanel(db *sql.DB, id string, r io.Reader) ([]byte, error) {
	data, err := limitedInput(r, 64<<10)
	if err != nil {
		return nil, err
	}
	var plan panelPlan
	if err := decode(data, &plan); err != nil {
		return nil, err
	}
	if err := plan.validate(); err != nil {
		return nil, err
	}
	plan.Revision, err = resolve(plan.Revision, "commit")
	if err != nil {
		return nil, err
	}
	context, err := reviewContext([]string{plan.Revision, plan.Root, strconv.Itoa(plan.Depth), strconv.Itoa(plan.MaxBytes)})
	if err != nil {
		return nil, err
	}
	var graph graphResult
	if err := json.Unmarshal(context, &graph); err != nil {
		return nil, err
	}
	sources := 0
	for _, node := range graph.Nodes {
		if node.Kind == "source" {
			sources++
		}
	}
	if sources > plan.MaxSources {
		return nil, fmt.Errorf("packet contains %d sources; budget is %d", sources, plan.MaxSources)
	}
	bodies := map[string]string{}
	remaining := plan.MaxBytes - len(context)
	for _, node := range graph.Nodes {
		if node.Body == "" {
			continue
		}
		if _, ok := bodies[node.Body]; ok {
			continue
		}
		body, err := git("cat-file", "blob", plan.Revision+":"+node.Body)
		if err != nil {
			return nil, err
		}
		remaining -= len(body)
		if remaining < 0 {
			return nil, fmt.Errorf("linked Markdown exceeds the brief budget")
		}
		bodies[node.Body] = string(body)
	}
	brief, err := encode(panelBrief{Criteria: plan.Criteria, Context: context, Bodies: bodies})
	if err != nil {
		return nil, err
	}
	if len(brief) > plan.MaxBytes {
		return nil, fmt.Errorf("brief needs %d bytes; budget is %d", len(brief), plan.MaxBytes)
	}
	config, err := encode(plan)
	if err != nil {
		return nil, err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(brief))
	_, err = db.Exec(`INSERT INTO panels_v1 VALUES(?,?,?,?,unixepoch()+?) ON CONFLICT(id) DO NOTHING`, id, config, brief, digest, plan.Minutes*60)
	if err != nil {
		return nil, err
	}
	var stored []byte
	var deadline int64
	if err := db.QueryRow("SELECT plan,deadline FROM panels_v1 WHERE id=?", id).Scan(&stored, &deadline); err != nil {
		return nil, err
	}
	if !bytes.Equal(config, stored) {
		return nil, fmt.Errorf("panel %q already exists with different inputs", id)
	}
	return encode(struct {
		Panel    string `json:"panel"`
		Revision string `json:"revision"`
		Digest   string `json:"brief_sha256"`
		Deadline int64  `json:"deadline_unix"`
	}{id, plan.Revision, digest, deadline})
}

const panelUsage = "usage: df panel start ID < plan.json | packet ID REVIEWER | submit ID REVIEWER < result.json | run ID REVIEWER /absolute/adapter | report ID"

func runPanel(args []string, r io.Reader) ([]byte, error) {
	if len(args) < 2 || strings.TrimSpace(args[1]) == "" {
		return nil, errors.New(panelUsage)
	}
	action, id := args[0], args[1]
	arity := map[string]int{"start": 2, "report": 2, "packet": 3, "submit": 3, "run": 4}
	if len(args) != arity[action] {
		return nil, errors.New(panelUsage)
	}
	db, err := openPanel()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if action == "start" {
		return startPanel(db, id, r)
	}
	var planBytes, brief []byte
	var digest string
	var expired bool
	err = db.QueryRow("SELECT plan,brief,digest,unixepoch()>=deadline FROM panels_v1 WHERE id=?", id).Scan(&planBytes, &brief, &digest, &expired)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("unknown panel %q", id)
	}
	if err != nil {
		return nil, err
	}
	var plan panelPlan
	if err := decode(planBytes, &plan); err != nil {
		return nil, err
	}
	if action == "report" {
		return panelReport(db, id, plan, digest, expired)
	}
	reviewer := args[2]
	if !slices.Contains(plan.Reviewers, reviewer) {
		return nil, fmt.Errorf("unassigned reviewer %q", reviewer)
	}
	if action == "packet" {
		if expired {
			return nil, fmt.Errorf("panel deadline reached")
		}
		return brief, nil
	}
	if action == "run" {
		return dispatchPanel(db, id, reviewer, args[3], plan.MaxBytes, brief, digest)
	}
	return submitPanel(db, id, reviewer, plan.MaxBytes, brief, digest, r)
}

func submitPanel(db *sql.DB, id, reviewer string, limit int, brief []byte, digest string, r io.Reader) ([]byte, error) {
	raw, err := limitedInput(r, limit)
	if err != nil {
		return nil, err
	}
	var review panelReview
	if err := decode(raw, &review); err != nil {
		return nil, err
	}
	if review.Brief != digest {
		return nil, fmt.Errorf("review digest differs from the issued brief")
	}
	switch review.Outcome {
	case "accept", "request_changes", "insufficient_evidence":
	default:
		return nil, fmt.Errorf("unknown review outcome")
	}
	if len(review.Findings) == 0 {
		return nil, fmt.Errorf("provide at least one finding")
	}
	var packet struct {
		Context graphResult `json:"context"`
	}
	if err := json.Unmarshal(brief, &packet); err != nil {
		return nil, err
	}
	visible := map[string]bool{}
	for _, n := range packet.Context.Nodes {
		visible[n.ID] = true
	}
	for _, f := range review.Findings {
		if !visible[f.Record] || strings.TrimSpace(f.Text) == "" {
			return nil, fmt.Errorf("each finding needs text and an ID from the issued packet")
		}
	}
	data, err := encode(review)
	if err != nil {
		return nil, err
	}
	// Test the deadline in the write itself, after acquiring the writer lock.
	_, err = db.Exec(`INSERT INTO panel_reviews_v1 SELECT id,?,? FROM panels_v1
	    WHERE id=? AND unixepoch()<deadline ON CONFLICT(panel,reviewer) DO NOTHING`, reviewer, data, id)
	if err != nil {
		return nil, err
	}
	var saved []byte
	err = db.QueryRow("SELECT result FROM panel_reviews_v1 WHERE panel=? AND reviewer=?", id, reviewer).Scan(&saved)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("panel deadline reached")
	}
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(data, saved) {
		return nil, fmt.Errorf("reviewer already submitted different findings")
	}
	return encode(struct {
		Reviewer  string `json:"reviewer"`
		Submitted bool   `json:"submitted"`
	}{reviewer, true})
}

func panelReport(db *sql.DB, id string, plan panelPlan, digest string, expired bool) ([]byte, error) {
	rows, err := db.Query("SELECT reviewer,result FROM panel_reviews_v1 WHERE panel=?", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	reviews := map[string]json.RawMessage{}
	for rows.Next() {
		var name string
		var data []byte
		if err := rows.Scan(&name, &data); err != nil {
			return nil, err
		}
		reviews[name] = data
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	attempts := map[string]string{}
	dispatches, err := db.Query("SELECT reviewer,state FROM panel_dispatch_v1 WHERE panel=?", id)
	if err != nil {
		return nil, err
	}
	defer dispatches.Close()
	for dispatches.Next() {
		var name, state string
		if err := dispatches.Scan(&name, &state); err != nil {
			return nil, err
		}
		attempts[name] = state
	}
	if err := dispatches.Err(); err != nil {
		return nil, err
	}
	var pending []string
	for _, name := range plan.Reviewers {
		if reviews[name] == nil {
			pending = append(pending, name)
		}
	}
	state := "complete"
	if len(pending) > 0 {
		state = "waiting"
		if expired {
			state = "expired"
		} else {
			reviews = nil
		}
	}
	return encode(struct {
		Panel    string                     `json:"panel"`
		State    string                     `json:"state"`
		Revision string                     `json:"revision"`
		Digest   string                     `json:"brief_sha256"`
		Pending  []string                   `json:"pending,omitempty"`
		Reviews  map[string]json.RawMessage `json:"reviews,omitempty"`
		Attempts map[string]string          `json:"attempts,omitempty"`
	}{id, state, plan.Revision, digest, pending, reviews, attempts})
}

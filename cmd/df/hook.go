package main

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Both hosts use this envelope for synchronous command hooks. Replies contain
// only the fields supported by the event that invoked the command.
type hookOutput struct {
	Event    string `json:"hookEventName"`
	Context  string `json:"additionalContext,omitempty"`
	Decision string `json:"permissionDecision,omitempty"`
	Reason   string `json:"permissionDecisionReason,omitempty"`
}

func hookReply(out hookOutput) ([]byte, error) {
	return encode(struct {
		Output hookOutput `json:"hookSpecificOutput"`
	}{out})
}

func hostHook(args []string, input io.Reader) ([]byte, error) {
	// The host matcher chooses the tools covered by this optional hook.
	// Always deny when invoked. The contents of a tool call cannot lift it.
	if len(args) == 1 && args[0] == "review-only" {
		return hookReply(hookOutput{Event: "PreToolUse", Decision: "deny", Reason: "This tool is disabled by the Design First review-only hook."})
	}
	events := map[string]string{"session-start": "SessionStart", "pre-compact": "PreCompact", "tool-result": "PostToolUse", "recover": "SessionStart"}
	var draftPath string
	if len(args) == 3 && args[0] == "pre-compact" {
		draftPath = args[2]
		if !filepath.IsAbs(draftPath) {
			return nil, fmt.Errorf("use an absolute staged findings path")
		}
		args = args[:2]
	}
	if len(args) != 2 || events[args[0]] == "" || args[1] == "" {
		return nil, fmt.Errorf("usage: df hook session-start PACKAGE | df hook pre-compact PACKAGE [FINDINGS.json] | df hook recover PACKAGE | df hook tool-result PACKAGE | df hook review-only")
	}
	const maxEvent = 64 << 10
	data, err := io.ReadAll(io.LimitReader(input, maxEvent+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxEvent {
		return nil, fmt.Errorf("host event exceeds %d bytes", maxEvent)
	}
	var event struct {
		Event    string          `json:"hook_event_name"`
		Cwd      string          `json:"cwd"`
		Session  string          `json:"session_id"`
		Tool     string          `json:"tool_name"`
		Call     string          `json:"tool_use_id"`
		Response json.RawMessage `json:"tool_response"`
		Failure  json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(data, &event); err != nil {
		return nil, err
	}
	compact := args[0] == "pre-compact"
	toolResult := args[0] == "tool-result"
	expectedEvent := events[args[0]]
	if toolResult && event.Event == "PostToolUseFailure" {
		expectedEvent = event.Event
	}
	if (compact || toolResult || args[0] == "recover") && (event.Session == "" || len(event.Session) > 256) {
		return nil, fmt.Errorf("invalid host session ID")
	}
	if toolResult && (event.Call == "" || len(event.Call) > 256 || event.Tool == "" || len(event.Tool) > 256) {
		return nil, fmt.Errorf("tool result requires a tool name and call ID of 1..256 bytes")
	}
	if event.Event != expectedEvent || !filepath.IsAbs(event.Cwd) {
		return nil, fmt.Errorf("expected %s with an absolute cwd", expectedEvent)
	}

	// Use the hook's worktree as the scope. In particular, another worktree
	// sharing the same Git common directory cannot select this one's session.
	root, err := git("rev-parse", "--show-toplevel")
	if err != nil {
		return nil, err
	}
	hostRoot, err := git("-C", event.Cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(root, hostRoot) {
		return nil, nil
	}
	location, err := workflowLocation(event.Cwd)
	if err != nil {
		return nil, err
	}
	if _, err = os.Stat(location.Path); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	query := location.Query()
	if compact || toolResult {
		query.Set("mode", "rw")
	} else {
		query.Set("mode", "ro")
	}
	location.RawQuery = query.Encode()
	db, err := sql.Open("sqlite", location.String())
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var state []byte
	err = db.QueryRow("SELECT payload FROM checkpoints_v1 WHERE package=? ORDER BY version DESC LIMIT 1", args[1]).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var c checkpoint
	if err := decode(state, &c); err != nil {
		return nil, err
	}
	// Match either the local proposal branch or its configured upstream.
	ref, err := git("-C", event.Cwd, "rev-parse", "--symbolic-full-name", "HEAD")
	if err != nil {
		return nil, err
	}
	branch := strings.TrimSpace(string(ref))
	if !strings.HasPrefix(branch, "refs/heads/") {
		return nil, nil
	}
	if branch != c.HeadRef {
		upstream, err := git("-C", event.Cwd, "rev-parse", "--symbolic-full-name", "@{upstream}")
		if err != nil || strings.TrimSpace(string(upstream)) != c.HeadRef {
			return nil, nil
		}
	}
	if args[0] == "recover" {
		return recoverFindings(db, args[1], event.Session)
	}
	head, err := resolve("HEAD", "commit")
	if err != nil {
		return nil, err
	}
	if toolResult {
		payload := event.Response
		if event.Event == "PostToolUseFailure" {
			payload = event.Failure
		}
		if len(payload) == 0 {
			return nil, fmt.Errorf("missing tool result payload")
		}
		if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS tool_results_v1 (
  package TEXT, session TEXT, call TEXT, event TEXT, tool TEXT, version INTEGER, head TEXT, result_sha256 TEXT,
  PRIMARY KEY(package,session,call,event))`); err != nil {
			return nil, err
		}
		digest := fmt.Sprintf("%x", sha256.Sum256(payload))
		var storedTool, storedDigest string
		// A replay can arrive after the checkout moves. Compare the immutable host payload.
		_, err := db.Exec("INSERT INTO tool_results_v1 VALUES(?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING", args[1], event.Session, event.Call, event.Event, event.Tool, c.Version, head, digest)
		if err != nil {
			return nil, err
		}
		err = db.QueryRow("SELECT tool,result_sha256 FROM tool_results_v1 WHERE package=? AND session=? AND call=? AND event=?", args[1], event.Session, event.Call, event.Event).Scan(&storedTool, &storedDigest)
		if err == nil && (storedTool != event.Tool || storedDigest != digest) {
			return nil, fmt.Errorf("conflicting tool result for an existing call")
		}
		return nil, err
	}
	base, err := resolve(c.BaseRef, "commit")
	if err != nil {
		return nil, err
	}
	freshness := "The checkout and target match the saved revisions."
	proposal, err := resolve(c.HeadRef, "commit")
	if err != nil {
		return nil, err
	}
	if compact {
		if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS compactions_v1 (
			package TEXT, session TEXT, version INTEGER, head TEXT, base TEXT, proposal TEXT,
			PRIMARY KEY(package,session,version,head,base,proposal))`); err != nil {
			return nil, err
		}
		return nil, saveCompaction(db, args[1], event.Session, c.Version, head, base, proposal, draftPath)
	}
	if c.Head != head || c.Head != proposal || c.Base != base {
		freshness = "The checkout or target has moved since this checkpoint."
	}
	// Only structured metadata goes into privileged host context. Review text,
	// tool input and transcripts stay out of the response.
	context := fmt.Sprintf("Design First work package %q is %s at checkpoint %d. Saved proposal %s, target %s. %s", args[1], c.State, c.Version, c.Head, c.Base, freshness)
	version, err := sessionCheckpoint(db, args[1], event.Session)
	if err != nil {
		return nil, err
	}
	if version > 0 {
		context += fmt.Sprintf(" This session last compacted at checkpoint %d.", version)
	}
	return hookReply(hookOutput{Event: "SessionStart", Context: context})
}

// Load the latest checkpoint saved by this session before compaction. A new
// installation can read existing workflow databases without migrating them.
func sessionCheckpoint(db *sql.DB, workPackage, session string) (int, error) {
	if session == "" {
		return 0, nil
	}
	var exists bool
	if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE name='compactions_v1' AND type='table')").Scan(&exists); err != nil || !exists {
		return 0, err
	}
	var version int
	err := db.QueryRow("SELECT COALESCE(MAX(version),0) FROM compactions_v1 WHERE package=? AND session=?", workPackage, session).Scan(&version)
	return version, err
}

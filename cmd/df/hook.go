package main

import (
	"bytes"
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
	if len(args) != 2 || args[0] != "session-start" || args[1] == "" {
		return nil, fmt.Errorf("usage: df hook session-start PACKAGE | df hook review-only")
	}
	const maxEvent = 64 << 10
	data, err := io.ReadAll(io.LimitReader(input, maxEvent+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxEvent {
		return nil, fmt.Errorf("session start event exceeds %d bytes", maxEvent)
	}
	var event struct {
		Event string `json:"hook_event_name"`
		Cwd   string `json:"cwd"`
	}
	if err := json.Unmarshal(data, &event); err != nil {
		return nil, err
	}
	if event.Event != "SessionStart" || !filepath.IsAbs(event.Cwd) {
		return nil, fmt.Errorf("expected SessionStart with an absolute cwd")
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
	query.Set("mode", "ro")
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
	head, err := resolve("HEAD", "commit")
	if err != nil {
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
	if c.Head != head || c.Head != proposal || c.Base != base {
		freshness = "The checkout or target has moved since this checkpoint."
	}
	// Only structured metadata goes into privileged host context. Review text,
	// tool input and transcripts stay out of the response.
	context := fmt.Sprintf("Design First work package %q is %s at checkpoint %d. Saved proposal %s, target %s. %s", args[1], c.State, c.Version, c.Head, c.Base, freshness)
	return hookReply(hookOutput{Event: "SessionStart", Context: context})
}

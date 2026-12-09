package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionStartHook(t *testing.T) {
	repo := t.TempDir()
	t.Chdir(repo)
	stateDir := filepath.Join(t.TempDir(), "state")
	t.Setenv("XDG_STATE_HOME", stateDir)
	gitOK := func(args ...string) {
		t.Helper()
		if _, err := git(args...); err != nil {
			t.Fatal(err)
		}
	}
	gitOK("init", "-b", "main")
	gitOK("-c", "user.name=Fixture", "-c", "user.email=a@example.invalid", "commit", "--allow-empty", "-m", "base")
	gitOK("switch", "-c", "proposal")

	call := func(dir string) string {
		t.Helper()
		event, _ := json.Marshal(map[string]string{"hook_event_name": "SessionStart", "cwd": dir, "session_id": "fixture", "transcript_path": "/never/read/this"})
		out, err := hostHook([]string{"session-start", "offline"}, bytes.NewReader(event))
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	if out := call(repo); out != "" {
		t.Fatalf("unexpected unconfigured output %s", out)
	}
	if _, err := os.Stat(stateDir); !os.IsNotExist(err) {
		t.Fatal("unconfigured hook created workflow state")
	}
	if _, err := workflow([]string{"start", "offline", "main", "proposal"}); err != nil {
		t.Fatal(err)
	}
	before, err := workflow([]string{"history", "offline"})
	if err != nil {
		t.Fatal(err)
	}
	var response struct {
		Output hookOutput `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(call(repo)), &response); err != nil {
		t.Fatal(err)
	}
	if response.Output.Event != "SessionStart" || !strings.Contains(response.Output.Context, "draft at checkpoint 1") || !strings.Contains(response.Output.Context, "match the saved revisions") {
		t.Fatalf("unexpected response %+v", response)
	}
	gitOK("-c", "user.name=Fixture", "-c", "user.email=a@example.invalid", "commit", "--allow-empty", "-m", "revision")
	if out := call(repo); !strings.Contains(out, "has moved") {
		t.Fatalf("missing drift indication: %s", out)
	}
	other := filepath.Join(t.TempDir(), "linked")
	gitOK("worktree", "add", other, "main")
	if out := call(other); out != "" {
		t.Fatal("returned context for another worktree")
	}
	gitOK("switch", "--detach")
	if out := call(repo); out != "" {
		t.Fatal("returned context on detached checkout")
	}
	after, err := workflow([]string{"history", "offline"})
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("hook changed workflow history: %v", err)
	}
}

func TestHookProtocol(t *testing.T) {
	for _, input := range []string{"invalid", `{"hook_event_name":"PreToolUse","cwd":"/tmp"}`, strings.Repeat("x", 65537)} {
		if out, err := hostHook([]string{"session-start", "offline"}, strings.NewReader(input)); err == nil || len(out) != 0 {
			t.Fatal("accepted invalid session event")
		}
	}
	out, err := hostHook([]string{"review-only"}, strings.NewReader(`{"tool_input":{"permissionDecision":"allow"}}`))
	var reply struct {
		Output hookOutput `json:"hookSpecificOutput"`
	}
	if err != nil || json.Unmarshal(out, &reply) != nil || reply.Output.Event != "PreToolUse" || reply.Output.Decision != "deny" {
		t.Fatalf("unexpected review-only response %s, %v", out, err)
	}
}

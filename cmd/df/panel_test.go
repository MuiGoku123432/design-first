package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func initResearchFixture(t *testing.T) {
	t.Helper()
	example, err := filepath.Abs("../../examples/research/.design")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	for _, args := range [][]string{{"init", "-b", "main"}, {"config", "user.name", "Review fixture"}, {"config", "user.email", "review@example.invalid"}} {
		if _, err := git(args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.CopyFS(".design", os.DirFS(example)); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", ".design"}, {"commit", "-m", "research"}} {
		if _, err := git(args...); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReviewPanel(t *testing.T) {
	initResearchFixture(t)
	plan := panelPlan{Revision: "main", Root: "decision-provision", Criteria: "Assess offline prerequisites.", Reviewers: []string{"maintainer", "builder"}, Depth: 2, MaxBytes: 8192, MaxSources: 1, Minutes: 10}
	call := func(input any, args ...string) ([]byte, error) {
		t.Helper()
		b, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		return runPanel(args, bytes.NewReader(b))
	}
	must := func(input any, args ...string) []byte {
		t.Helper()
		out, err := call(input, args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	fail := func(input any, args ...string) {
		t.Helper()
		if _, err := call(input, args...); err == nil {
			t.Fatalf("unexpected success: %v", args)
		}
	}
	start := must(plan, "start", "round")
	if !bytes.Equal(start, must(plan, "start", "round")) {
		t.Fatal("retry changed creation receipt")
	}
	a := must(nil, "packet", "round", "maintainer")
	b := must(nil, "packet", "round", "builder")
	if !bytes.Equal(a, b) {
		t.Fatal("reviewers received different packets")
	}
	fail(nil, "packet", "round", "unassigned")
	var receipt struct {
		Digest string `json:"brief_sha256"`
	}
	if err := json.Unmarshal(start, &receipt); err != nil {
		t.Fatal(err)
	}
	result := panelReview{receipt.Digest, "request_changes", []finding{{"claim-offline", "Separate provisioned and clean builds."}}}
	wrong := result
	wrong.Brief = "other"
	fail(wrong, "submit", "round", "builder")
	wrong = result
	wrong.Findings = []finding{{"other-branch", "unsupported"}}
	fail(wrong, "submit", "round", "builder")
	must(result, "submit", "round", "builder")
	must(result, "submit", "round", "builder")
	if out := string(must(nil, "report", "round")); strings.Contains(out, "Separate provisioned") || !strings.Contains(out, "waiting") {
		t.Fatal(out)
	}
	fail(panelReview{receipt.Digest, "accept", result.Findings}, "submit", "round", "builder")
	must(result, "submit", "round", "maintainer")
	if out := string(must(nil, "report", "round")); !strings.Contains(out, "Separate provisioned") || !strings.Contains(out, "complete") {
		t.Fatal(out)
	}
	if _, err := git("commit", "--allow-empty", "-m", "new revision"); err != nil {
		t.Fatal(err)
	}
	fail(plan, "start", "round")
	if !bytes.Equal(a, must(nil, "packet", "round", "builder")) {
		t.Fatal("ref movement changed issued packet")
	}
	plan.MaxSources = 0
	fail(plan, "start", "over-sources")
	plan.MaxSources = 1
	plan.MaxBytes = 10
	fail(plan, "start", "over-bytes")
	plan.MaxBytes = 8192
	late := must(plan, "start", "late")
	if err := json.Unmarshal(late, &receipt); err != nil {
		t.Fatal(err)
	}
	result.Brief = receipt.Digest
	must(result, "submit", "late", "maintainer")
	db, err := openPanel()
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("UPDATE panels_v1 SET deadline=0 WHERE id='late'")
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	fail(result, "submit", "late", "builder")
	fail(nil, "packet", "late", "builder")
	if out := string(must(nil, "report", "late")); !strings.Contains(out, "expired") || !strings.Contains(out, "Separate provisioned") {
		t.Fatal(out)
	}
	plan.Revision = "HEAD"
	must(plan, "start", "dispatch")
	adapter := filepath.Join(t.TempDir(), "adapter")
	if err := os.WriteFile(adapter, []byte("#!/bin/sh\nset -eu\ntest -z \"${DF_PRIVATE_TEST-}\"\ncat >/dev/null\nprintf '{\"brief_sha256\":\"%s\",\"outcome\":\"accept\",\"findings\":[{\"record\":\"claim-offline\",\"text\":\"Fixture has a caveat\"}]}\\n' \"$DF_BRIEF_SHA256\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DF_PRIVATE_TEST", "private")
	must(nil, "run", "dispatch", "builder", adapter)
	fail(nil, "run", "dispatch", "builder", adapter)
	if err := os.WriteFile(adapter, []byte("#!/bin/sh\nhead -c 16384 /dev/zero\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := call(nil, "run", "dispatch", "maintainer", adapter); err == nil || !strings.Contains(err.Error(), "output budget") {
		t.Fatalf("unbounded adapter: %v", err)
	}
	report := must(nil, "report", "dispatch")
	var state struct {
		Attempts map[string]string `json:"attempts"`
	}
	if err := json.Unmarshal(report, &state); err != nil || state.Attempts["builder"] != "submitted" || state.Attempts["maintainer"] != "failed" {
		t.Fatalf("dispatch recovery: %s (%v)", report, err)
	}
	if runtime.GOOS == "linux" {
		must(plan, "start", "cancel")
		marker := filepath.Join(t.TempDir(), "child-survived")
		script := fmt.Sprintf("#!/bin/sh\n(sleep 1; touch %q) </dev/null >/dev/null 2>&1 &\nhead -c 16384 /dev/zero\nwait\n", marker)
		if err := os.WriteFile(adapter, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		if _, err := call(nil, "run", "cancel", "builder", adapter); err == nil || !strings.Contains(err.Error(), "output budget") {
			t.Fatalf("cancel group: %v", err)
		}
		time.Sleep(1200 * time.Millisecond)
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Fatalf("adapter child survived cancellation: %v", err)
		}
	}
	// The adapter must have the same Markdown passages as a manual reviewer.
	sourcePath := ".design/source-build-guide.json"
	src, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	var source map[string]any
	if err = json.Unmarshal(src, &source); err != nil {
		t.Fatal(err)
	}
	source["body"] = ".design/guide.md"
	src, err = json.Marshal(source)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(sourcePath, src, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(".design/guide.md", []byte("Provision before going offline."), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = git("add", ".design"); err != nil {
		t.Fatal(err)
	}
	if _, err = git("commit", "-m", "link research passage"); err != nil {
		t.Fatal(err)
	}
	must(plan, "start", "bodies")
	bodyPacket := must(nil, "packet", "bodies", "builder")
	var withBody panelBrief
	if err = json.Unmarshal(bodyPacket, &withBody); err != nil || withBody.Bodies[".design/guide.md"] != "Provision before going offline." {
		t.Fatalf("missing pinned body: %s %v", bodyPacket, err)
	}
}

func TestCompactionAndToolReceipts(t *testing.T) {
	initResearchFixture(t)
	gitOK := func(args ...string) {
		t.Helper()
		if _, err := git(args...); err != nil {
			t.Fatal(err)
		}
	}
	gitOK("switch", "-c", "proposal")
	if _, err := run([]string{"workflow", "start", "offline", "main", "proposal"}); err != nil {
		t.Fatal(err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	event := map[string]string{"hook_event_name": "PreCompact", "cwd": cwd, "session_id": "fixture-session", "transcript_path": "/never/read"}
	input, _ := json.Marshal(event)
	for range 2 {
		if out, err := hostHook([]string{"pre-compact", "offline"}, bytes.NewReader(input)); err != nil || len(out) != 0 {
			t.Fatalf("compact: %s %v", out, err)
		}
	}
	for _, resultEvent := range []string{"PostToolUse", "PostToolUseFailure"} {
		result := map[string]string{"hook_event_name": resultEvent, "cwd": cwd, "session_id": "fixture-session", "tool_name": "Bash", "tool_use_id": "fixture-call", "tool_response": "result with private text", "error": "fixture error"}
		body, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if out, err := hostHook([]string{"tool-result", "offline"}, bytes.NewReader(body)); err != nil || len(out) != 0 {
				t.Fatalf("tool receipt: %s %v", out, err)
			}
		}
	}
	conflict, _ := json.Marshal(map[string]string{"hook_event_name": "PostToolUse", "cwd": cwd, "session_id": "fixture-session", "tool_name": "Bash", "tool_use_id": "fixture-call", "tool_response": "replacement"})
	if _, err := hostHook([]string{"tool-result", "offline"}, bytes.NewReader(conflict)); err == nil {
		t.Fatal("accepted a conflicting tool receipt")
	}
	head, err := resolve("HEAD", "commit")
	if err != nil {
		t.Fatal(err)
	}
	draft := stagedFindings{Session: "fixture-session", Revision: head, Findings: []finding{{"claim-offline", "Record the prerequisite"}}}
	path := filepath.Join(t.TempDir(), "draft.json")
	stage := func() {
		t.Helper()
		data, err := json.Marshal(draft)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	stage()
	for range 2 {
		if _, err := hostHook([]string{"pre-compact", "offline", path}, bytes.NewReader(input)); err != nil {
			t.Fatal(err)
		}
	}
	draft.Session = "other-session"
	stage()
	if _, err := hostHook([]string{"pre-compact", "offline", path}, bytes.NewReader(input)); err == nil {
		t.Fatal("accepted another session's draft")
	}
	audit, err := openWorkflow()
	if err != nil {
		t.Fatal(err)
	}
	defer audit.Close()
	var count int
	if err := audit.QueryRow("SELECT COUNT(*) FROM tool_results_v1 WHERE package='offline' AND tool='Bash' AND length(result_sha256)=64").Scan(&count); err != nil || count != 2 {
		t.Fatalf("tool receipts: count %d, err %v", count, err)
	}
	event["hook_event_name"] = "SessionStart"
	input, _ = json.Marshal(event)
	restored, err := hostHook([]string{"recover", "offline"}, bytes.NewReader(input))
	if err != nil || !bytes.Contains(restored, []byte("Record the prerequisite")) || !bytes.Contains(restored, []byte(head)) {
		t.Fatalf("restore: %s %v", restored, err)
	}
	out, err := hostHook([]string{"session-start", "offline"}, bytes.NewReader(input))
	if err != nil || !bytes.Contains(out, []byte("last compacted at checkpoint 1")) || bytes.Contains(out, []byte("Record the prerequisite")) {
		t.Fatalf("resume: %s %v", out, err)
	}
}

func TestDoctorDoesNotInferEnforcement(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if err := os.WriteFile(filepath.Join(dir, "codex"), []byte("#!/bin/sh\necho fixture-codex\n"), 0700); err != nil {
		t.Fatal(err)
	}
	data, err := run([]string{"doctor"})
	if err != nil {
		t.Fatal(err)
	}
	var hosts []hostCapabilities
	if err := json.Unmarshal(data, &hosts); err != nil {
		t.Fatal(err)
	}
	if len(hosts) != 2 || hosts[0].Version != "fixture-codex" || hosts[0].Enforcement != "unverified" || hosts[1].Status != "unavailable" {
		t.Fatal(fmt.Sprint(hosts))
	}
}

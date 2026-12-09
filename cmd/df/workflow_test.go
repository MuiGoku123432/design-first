package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The parent starts this fixture in its temporary Git repository. Exit with a
// transaction open to exercise SQLite recovery on the next CLI invocation.
func TestWorkflowInterruptedWriter(t *testing.T) {
	if os.Getenv("DF_TEST_CRASH_WRITER") != "1" {
		t.Skip("subprocess fixture")
	}
	db, err := openWorkflow()
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec("INSERT INTO checkpoints_v1 VALUES ('offline', 3, 'partial', X'00')"); err != nil {
		t.Fatal(err)
	}
	os.Exit(73)
}

// Exercise the persistent commands with the same real commits, trusted policy
// and detached signature used by the handoff acceptance fixture.
func testDurableReview(t *testing.T, policyPath, signature string) {
	call := func(args ...string) []byte {
		t.Helper()
		data, err := run(append([]string{"workflow"}, args...))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	call("start", "offline", "main", "proposal")
	submission := call("submit", "offline", "1", policyPath)
	if got := call("status", "offline"); !bytes.Equal(got, submission) {
		t.Fatal("restart lost submitted checkpoint")
	}
	child := exec.Command(os.Args[0], "-test.run=^TestWorkflowInterruptedWriter$")
	child.Env = append(os.Environ(), "DF_TEST_CRASH_WRITER=1")
	output, err := child.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 73 {
		t.Fatalf("crash fixture failed: %v %s", err, output)
	}
	if got := call("status", "offline"); !bytes.Equal(got, submission) {
		t.Fatal("uncommitted transition survived process exit")
	}
	config, err := os.ReadFile(policyPath)
	if err != nil {
		t.Fatal(err)
	}
	var self policy
	if err := decode(config, &self); err != nil {
		t.Fatal(err)
	}
	self.Reviewer = self.Author
	config, err = encode(self)
	if err != nil {
		t.Fatal(err)
	}
	selfPath := filepath.Join(t.TempDir(), "trust.json")
	if err := os.WriteFile(selfPath, config, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := run([]string{"workflow", "finish", "offline", "2", selfPath, signature}); err == nil {
		t.Fatal("completed with self-review policy")
	}
	if _, err := run([]string{"workflow", "finish", "offline", "2", policyPath, signature + ".missing"}); err == nil {
		t.Fatal("completed without approval")
	}
	// Both editors observed version 2. Only one feedback note may take it.
	type reply struct {
		note string
		err  error
	}
	replies := make(chan reply, 2)
	for _, note := range []string{"Review the offline test", "Clarify acceptance criteria"} {
		go func() {
			_, err := run([]string{"workflow", "feedback", "offline", "2", note})
			replies <- reply{note, err}
		}()
	}
	first, second := <-replies, <-replies
	if (first.err == nil) == (second.err == nil) {
		t.Fatalf("wanted exactly one concurrent winner: %v, %v", first.err, second.err)
	}
	winner := first.note
	if first.err != nil {
		winner = second.note
	}
	if got := call("feedback", "offline", "2", winner); !bytes.Equal(got, call("status", "offline")) {
		t.Fatal("retry changed feedback")
	}
	call("submit", "offline", "3", policyPath)
	done := call("finish", "offline", "4", policyPath, signature)
	if !bytes.Equal(done, call("finish", "offline", "4", policyPath, signature)) {
		t.Fatal("completion replay changed")
	}
	var history []checkpoint
	if err := decode(call("history", "offline"), &history); err != nil {
		t.Fatal(err)
	}
	if len(history) != 5 || history[2].Feedback != winner || history[4].State != "completed" {
		t.Fatalf("unexpected history: %+v", history)
	}
}

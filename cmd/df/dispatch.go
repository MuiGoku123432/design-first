package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

type reviewOutput struct {
	buf      bytes.Buffer
	limit    int
	cancel   context.CancelFunc
	exceeded bool
}

func (w *reviewOutput) Write(p []byte) (int, error) {
	if len(p) > w.limit-w.buf.Len() {
		w.exceeded = true
		w.cancel()
		return 0, fmt.Errorf("adapter output exceeds %d bytes", w.limit)
	}
	return w.buf.Write(p)
}

func dispatchPanel(db *sql.DB, id, reviewer, program string, limit int, brief []byte, digest string) (receipt []byte, resultErr error) {
	if !filepath.IsAbs(program) {
		return nil, fmt.Errorf("specify an absolute path to a trusted review adapter")
	}
	info, err := os.Stat(program)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return nil, fmt.Errorf("adapter must be executable")
	}
	tmp, err := os.MkdirTemp("", "df-reviewer-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	// Reserve the single automatic attempt before starting the process. A crash
	// after reservation cannot silently duplicate provider work.
	var deadline int64
	err = db.QueryRow(`INSERT INTO panel_dispatch_v1 SELECT id,?,'reserved' FROM panels_v1
	WHERE id=? AND unixepoch()<deadline AND NOT EXISTS(SELECT 1 FROM panel_reviews_v1 WHERE panel=? AND reviewer=?)
	ON CONFLICT DO NOTHING RETURNING (SELECT deadline FROM panels_v1 WHERE id=?)`, reviewer, id, id, reviewer, id).Scan(&deadline)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("slot completed, already dispatched, or expired; inspect the panel report")
	}
	if err != nil {
		return nil, err
	}
	defer func() {
		state := "submitted"
		if resultErr != nil {
			state = "failed"
		}
		_, err := db.Exec("UPDATE panel_dispatch_v1 SET state=? WHERE panel=? AND reviewer=?", state, id, reviewer)
		if err != nil {
			resultErr = errors.Join(resultErr, err)
		}
	}()
	ctx, cancel := context.WithDeadline(context.Background(), time.Unix(deadline, 0))
	defer cancel()
	out := reviewOutput{limit: limit, cancel: cancel}
	cmd := exec.CommandContext(ctx, program)
	configureAdapterCancellation(cmd)
	cmd.Dir = tmp
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "DF_REVIEWER=" + reviewer, "DF_BRIEF_SHA256=" + digest}
	cmd.Stdin = bytes.NewReader(brief)
	cmd.Stdout = &out
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		if out.exceeded {
			return nil, fmt.Errorf("review adapter exceeded its output budget")
		}
		if ctx.Err() != nil {
			return nil, fmt.Errorf("review adapter deadline reached")
		}
		return nil, fmt.Errorf("review adapter failed: %w", err)
	}
	return submitPanel(db, id, reviewer, limit, brief, digest, bytes.NewReader(out.buf.Bytes()))
}

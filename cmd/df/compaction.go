package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

type stagedFindings struct {
	Session  string    `json:"session_id"`
	Revision string    `json:"revision"`
	Findings []finding `json:"findings"`
}

// The trusted hook configuration selects the draft file, never the event payload.
func readStagedFindings(path, session, head string) ([]byte, error) {
	if path == "" {
		return nil, nil
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("staged findings must be a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := limitedInput(f, 64<<10)
	if err != nil {
		return nil, err
	}
	var draft stagedFindings
	if err := decode(data, &draft); err != nil {
		return nil, err
	}
	if draft.Session != session || draft.Revision != head {
		return nil, fmt.Errorf("staged findings do not match this session and commit")
	}
	if len(draft.Findings) == 0 {
		return nil, nil
	}
	snap, err := readSnapshot(head)
	if err != nil {
		return nil, err
	}
	for _, item := range draft.Findings {
		if snap.paths[item.Record] == "" || strings.TrimSpace(item.Text) == "" {
			return nil, fmt.Errorf("each staged finding requires a record at the current commit and nonempty text")
		}
	}
	return encode(draft)
}

func saveCompaction(db *sql.DB, pkg, session string, version int, head, base, proposal, path string) error {
	draft, err := readStagedFindings(path, session, head)
	if err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("INSERT INTO compactions_v1 VALUES(?,?,?,?,?,?) ON CONFLICT DO NOTHING", pkg, session, version, head, base, proposal); err != nil {
		return err
	}
	if draft != nil {
		if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS session_findings_v1(package TEXT,session TEXT,version INTEGER,draft BLOB,UNIQUE(package,session))`); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO session_findings_v1 VALUES(?,?,?,?) ON CONFLICT(package,session) DO UPDATE SET version=excluded.version,draft=excluded.draft", pkg, session, version, draft); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func recoverFindings(db *sql.DB, pkg, session string) ([]byte, error) {
	var exists bool
	if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE name='session_findings_v1' AND type='table')").Scan(&exists); err != nil {
		return nil, err
	}
	var draft json.RawMessage
	var version int
	if exists {
		err := db.QueryRow("SELECT version,draft FROM session_findings_v1 WHERE package=? AND session=? LIMIT 1", pkg, session).Scan(&version, &draft)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	return encode(struct {
		Version int             `json:"checkpoint"`
		Draft   json.RawMessage `json:"draft,omitempty"`
	}{version, draft})
}

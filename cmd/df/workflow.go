package main

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	_ "modernc.org/sqlite"
)

// A checkpoint is also its event. The (package, version) key is the delivery
// cursor, so committing a transition cannot leave its event unwritten.
type checkpoint struct {
	Package   string    `json:"package"`
	Version   int       `json:"version"`
	State     string    `json:"state"`
	BaseRef   string    `json:"base_ref"`
	HeadRef   string    `json:"head_ref"`
	Base      string    `json:"base"`
	Head      string    `json:"head"`
	Feedback  string    `json:"feedback,omitempty"`
	Candidate *manifest `json:"candidate,omitempty"`
}

func workflowLocation(cwd string) (url.URL, error) {
	common, err := git("-C", cwd, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return url.URL{}, err
	}
	root := os.Getenv("XDG_STATE_HOME")
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return url.URL{}, err
		}
		root = filepath.Join(home, ".local", "state")
	}
	if !filepath.IsAbs(root) {
		return url.URL{}, fmt.Errorf("workflow state directory must be absolute")
	}
	repo := sha256.Sum256([]byte(strings.TrimSpace(string(common))))
	dir := filepath.Join(root, "design-first", fmt.Sprintf("%x", repo))
	location := url.URL{Scheme: "file", Path: filepath.Join(dir, "workflow.db")}
	query := location.Query()
	query.Set("_pragma", "busy_timeout(5000)")
	location.RawQuery = query.Encode()
	return location, nil
}

func openWorkflow() (*sql.DB, error) {
	location, err := workflowLocation(".")
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(location.Path), 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", location.String())
	if err != nil {
		return nil, err
	}
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS checkpoints_v1 (
	    package TEXT NOT NULL, version INTEGER NOT NULL, request TEXT NOT NULL,
	    payload BLOB NOT NULL, PRIMARY KEY(package,version)
	)`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

const workflowUsage = "usage: df workflow start ID BASE_BRANCH HEAD_BRANCH | status ID | history ID | submit ID VERSION TRUST.json | feedback ID VERSION NOTE | finish ID VERSION TRUST.json APPROVAL.sig"

func branchRef(name string) (string, error) {
	out, err := git("rev-parse", "--symbolic-full-name", "--verify", "--end-of-options", name)
	if err != nil {
		return "", err
	}
	ref := strings.TrimSpace(string(out))
	if !strings.HasPrefix(ref, "refs/heads/") && !strings.HasPrefix(ref, "refs/remotes/") {
		return "", fmt.Errorf("%q must name a local or remote-tracking branch", name)
	}
	return ref, nil
}

func workflow(args []string) ([]byte, error) {
	if len(args) < 2 || strings.TrimSpace(args[1]) == "" {
		return nil, fmt.Errorf("%s", workflowUsage)
	}
	action, id := args[0], args[1]
	arity := map[string]int{"start": 4, "submit": 4, "feedback": 4, "finish": 5, "status": 2, "history": 2}
	if len(args) != arity[action] {
		return nil, fmt.Errorf("%s", workflowUsage)
	}
	db, err := openWorkflow()
	if err != nil {
		return nil, err
	}
	defer db.Close()

	if action == "history" {
		rows, err := db.Query("SELECT payload FROM checkpoints_v1 WHERE package=? ORDER BY version", id)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var history []checkpoint
		for rows.Next() {
			var data []byte
			var entry checkpoint
			if err := rows.Scan(&data); err != nil {
				return nil, err
			}
			if err := decode(data, &entry); err != nil {
				return nil, err
			}
			history = append(history, entry)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		if len(history) == 0 {
			return nil, fmt.Errorf("unknown work package %q", id)
		}
		return encode(history)
	}

	var latest []byte
	err = db.QueryRow("SELECT payload FROM checkpoints_v1 WHERE package=? ORDER BY version DESC LIMIT 1", id).Scan(&latest)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	current := checkpoint{Package: id}
	if latest != nil {
		if err := decode(latest, &current); err != nil {
			return nil, err
		}
	} else if action != "start" {
		return nil, fmt.Errorf("unknown work package %q", id)
	}
	if action == "status" {
		return latest, nil
	}

	expected := 0
	if action != "start" {
		expected, err = strconv.Atoi(args[2])
		if err != nil || expected < 1 {
			return nil, fmt.Errorf("expected a positive checkpoint version")
		}
	}
	requestBytes, err := encode(args)
	if err != nil {
		return nil, err
	}
	request := fmt.Sprintf("%x", sha256.Sum256(requestBytes))
	next := expected + 1
	if expected < current.Version {
		return replay(db, id, next, request)
	}
	if expected != current.Version {
		return nil, fmt.Errorf("expected version %d, current version is %d", expected, current.Version)
	}
	if err := advance(&current, action, args); err != nil {
		return nil, err
	}
	current.Version = next
	data, err := encode(current)
	if err != nil {
		return nil, err
	}
	res, err := db.Exec("INSERT INTO checkpoints_v1(package,version,request,payload) VALUES(?,?,?,?) ON CONFLICT(package,version) DO NOTHING", id, next, request, data)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return replay(db, id, next, request)
	}
	return data, nil
}

func replay(db *sql.DB, id string, version int, request string) ([]byte, error) {
	var stored string
	var data []byte
	if err := db.QueryRow("SELECT request,payload FROM checkpoints_v1 WHERE package=? AND version=?", id, version).Scan(&stored, &data); err != nil {
		return nil, err
	}
	if stored != request {
		return nil, fmt.Errorf("checkpoint %d already belongs to a different transition; read workflow status", version)
	}
	return data, nil
}

func advance(c *checkpoint, action string, args []string) error {
	var err error
	switch action {
	case "start":
		c.BaseRef, err = branchRef(args[2])
		if err != nil {
			return err
		}
		c.HeadRef, err = branchRef(args[3])
		if err != nil {
			return err
		}
		if c.BaseRef == c.HeadRef {
			return fmt.Errorf("target and proposal must be separate branches")
		}
		c.Base, err = resolve(c.BaseRef, "commit")
		if err != nil {
			return err
		}
		c.Head, err = resolve(c.HeadRef, "commit")
		c.State = "draft"
		return err
	case "feedback":
		if c.State != "in_review" || strings.TrimSpace(args[3]) == "" {
			return fmt.Errorf("feedback needs an in-review candidate and a nonempty note")
		}
		c.State = "changes_requested"
		c.Feedback = args[3]
		return nil
	case "submit", "finish":
		if action == "submit" && c.State != "draft" && c.State != "changes_requested" {
			return fmt.Errorf("submit requires a draft or requested changes")
		}
		if action == "finish" && (c.State != "in_review" || c.Candidate == nil) {
			return fmt.Errorf("finish requires a submitted candidate")
		}
		head, err := resolve(c.HeadRef, "commit")
		if err != nil {
			return err
		}
		candidate, trust, _, err := review(c.BaseRef, head, args[3])
		if err != nil {
			return err
		}
		if candidate.Package != c.Package {
			return fmt.Errorf("policy work package differs from %q", c.Package)
		}
		if action == "finish" {
			if head != c.Head || *c.Candidate != candidate {
				return fmt.Errorf("submission is stale; record feedback and resubmit the current candidate")
			}
			data, err := encode(candidate)
			if err != nil {
				return err
			}
			if err := verifyApproval(data, trust, args[4]); err != nil {
				return err
			}
			c.State = "completed"
		} else {
			c.State = "in_review"
			c.Feedback = ""
		}
		c.Candidate = &candidate
		c.Base = candidate.Base
		c.Head = head
	}
	return nil
}

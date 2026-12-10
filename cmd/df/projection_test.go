package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

// Evaluation-only projection. A file belongs to one fixture repository; the
// format version identifies its parser and edge semantics. Git remains canonical.
const projectionSchema = `
 CREATE TABLE revision (sha TEXT PRIMARY KEY) WITHOUT ROWID;
 CREATE TABLE node (rev TEXT, id TEXT, kind TEXT, path TEXT, blob TEXT, body TEXT, body_blob TEXT, payload BLOB NOT NULL, PRIMARY KEY(rev,id)) WITHOUT ROWID;
 CREATE TABLE edge (rev TEXT, src TEXT, dst TEXT, kind TEXT, locator TEXT, PRIMARY KEY(rev,src,dst,kind,locator)) WITHOUT ROWID;
 CREATE INDEX incoming ON edge(rev,dst,src);
 PRAGMA user_version=1;`

func openProjection(path string, create bool) (*sql.DB, error) {
	u := url.URL{Scheme: "file", Path: path}
	mode := "ro"
	if create {
		mode = "rwc"
	}
	u.RawQuery = "mode=" + mode
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if create {
		_, err = db.Exec(projectionSchema)
	} else {
		var version int
		if err = db.QueryRow("PRAGMA user_version").Scan(&version); err == nil && version != 1 {
			err = fmt.Errorf("unsupported projection version %d", version)
		}
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func ingestProjection(db *sql.DB, sha string) error {
	snap, err := readSnapshot(sha)
	if err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("INSERT INTO revision VALUES (?)", sha); err != nil {
		return err
	}
	nodes, err := tx.Prepare("INSERT INTO node VALUES(?,?,?,?,?,?,?,?)")
	if err != nil {
		return err
	}
	defer nodes.Close()
	edges, err := tx.Prepare("INSERT OR IGNORE INTO edge VALUES(?,?,?,?,?)")
	if err != nil {
		return err
	}
	defer edges.Close()
	for _, r := range snap.records {
		data, err := json.Marshal(r)
		if err != nil {
			return err
		}
		path := snap.paths[r.ID]
		if _, err = nodes.Exec(sha, r.ID, r.Kind, path, snap.blobs[path], r.Body, snap.blobs[r.Body], data); err != nil {
			return err
		}
		for _, e := range recordEdges(r) {
			if _, err = edges.Exec(sha, e.From, e.To, e.Type, e.Locator); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

const reachableSQL = `WITH RECURSIVE reached(id,depth) AS (
 SELECT id,0 FROM node WHERE rev=?1 AND id=?2
 UNION
 SELECT edge.dst,reached.depth+1 FROM reached JOIN edge ON edge.rev=?1 AND edge.src=reached.id WHERE reached.depth<?3
) `

func projectionContext(db *sql.DB, sha, root string, depth int) ([]byte, error) {
	packet := struct {
		graphResult
		Depth   int               `json:"depth"`
		Sources map[string]string `json:"sources"`
	}{graphResult{Revision: sha, Root: root, Edges: []graphEdge{}}, depth, map[string]string{}}
	rows, err := db.Query(reachableSQL+`SELECT payload,path FROM node WHERE rev=?1 AND id IN (SELECT id FROM reached) ORDER BY id`, sha, root, depth)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var path string
		var r record
		if err := rows.Scan(&raw, &path); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &r); err != nil {
			return nil, err
		}
		packet.Nodes = append(packet.Nodes, r)
		packet.Sources[r.ID] = sha + ":" + path
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(packet.Nodes) == 0 {
		return nil, fmt.Errorf("missing indexed root %q at %s", root, sha)
	}
	edges, err := db.Query(reachableSQL+`SELECT src,dst,kind,locator FROM edge WHERE rev=?1 AND src IN (SELECT id FROM reached WHERE depth<?3) ORDER BY src,dst,kind,locator`, sha, root, depth)
	if err != nil {
		return nil, err
	}
	defer edges.Close()
	for edges.Next() {
		var e graphEdge
		if err := edges.Scan(&e.From, &e.To, &e.Type, &e.Locator); err != nil {
			return nil, err
		}
		packet.Edges = append(packet.Edges, e)
	}
	if err := edges.Err(); err != nil {
		return nil, err
	}
	return encode(packet)
}

func projectionImpactIndex(db *sql.DB, sha string) (impactIndex, error) {
	out := impactIndex{records: map[string]impactVersion{}, incoming: map[string][]graphEdge{}}
	var known int
	if err := db.QueryRow("SELECT 1 FROM revision WHERE sha=?", sha).Scan(&known); err != nil {
		return out, err
	}
	rows, err := db.Query("SELECT id,kind,path,blob,body,body_blob FROM node WHERE rev=?", sha)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var v impactVersion
		if err := rows.Scan(&id, &v.Kind, &v.Path, &v.Blob, &v.Body, &v.BodyBlob); err != nil {
			return out, err
		}
		out.records[id] = v
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	edges, err := db.Query("SELECT src,dst,kind,locator FROM edge WHERE rev=? ORDER BY dst,src,kind,locator", sha)
	if err != nil {
		return out, err
	}
	defer edges.Close()
	for edges.Next() {
		var e graphEdge
		if err := edges.Scan(&e.From, &e.To, &e.Type, &e.Locator); err != nil {
			return out, err
		}
		out.incoming[e.To] = append(out.incoming[e.To], e)
	}
	return out, edges.Err()
}

func TestPersistentProjectionV1(t *testing.T) {
	f := makeEvalFixture(t)
	clone := f.clone(t)
	path := filepath.Join(t.TempDir(), "projection.db")
	for pass, repo := range []string{f.repo, clone} {
		t.Chdir(repo)
		writer, err := openProjection(path, true)
		if err != nil {
			t.Fatal(err)
		}
		for _, rev := range f.corpus.Revisions {
			if err := ingestProjection(writer, f.revisions[rev.Name].sha); err != nil {
				t.Fatal(err)
			}
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		reader, err := openProjection(path, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range f.corpus.Contexts {
			sha := f.revisions[q.Revision].sha
			got, err := projectionContext(reader, sha, q.Root, q.Depth)
			if err != nil {
				t.Fatal(err)
			}
			want := evalRun(t, "context", sha, q.Root, fmt.Sprint(q.Depth), "65536")
			if !bytes.Equal(got, want) {
				t.Fatalf("pass %d context %s differs from canonical packet", pass, q.Name)
			}
		}
		for _, q := range f.corpus.Impacts {
			base, head := f.revisions[q.Base].sha, f.revisions[q.Head].sha
			before, err := projectionImpactIndex(reader, base)
			if err != nil {
				t.Fatal(err)
			}
			after, err := projectionImpactIndex(reader, head)
			if err != nil {
				t.Fatal(err)
			}
			changes, err := changedRecords(before, after, q.Focus)
			if err != nil {
				t.Fatal(err)
			}
			got, err := encode(impactReport{base, head, changes, before.affected(changes), after.affected(changes)})
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, evalRun(t, "impact", base, head, q.Focus)) {
				t.Fatalf("pass %d impact %s differs from canonical report", pass, q.Name)
			}
		}
		if _, err := projectionContext(reader, f.revisions["hosted"].sha, "source-cache", 0); err == nil {
			t.Fatal("an offline-only root appeared on the hosted branch")
		}
		if err := reader.Close(); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}

func BenchmarkPersistentProjection(b *testing.B) {
	makeEvalFixture(b)
	fixtureGit(b, "switch", "offline")
	const root = "decision-deploy"
	sizes := []int{8, 512}
	for _, size := range sizes {
		if size > 8 {
			// Preserve the eight-record answer and add independent subsystem decisions.
			// This measures the cost of indexing unrelated records in a larger project.
			for i := 8; i < size; i++ {
				id := fmt.Sprintf("decision-larger-%03d", i)
				data, err := encode(record{Version: 1, ID: id, Kind: "decision", Text: "Independent deployment decision", Refs: []string{"requirement-replay"}})
				if err != nil {
					b.Fatal(err)
				}
				if err = os.WriteFile(filepath.Join(".design", id+".json"), data, 0600); err != nil {
					b.Fatal(err)
				}
			}
			fixtureGit(b, "add", ".design")
			fixtureGit(b, "commit", "-qm", "larger corpus")
		}
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			dir := b.TempDir()
			path := filepath.Join(dir, "projection.db")
			pin := func() string {
				sha, err := resolve("HEAD", "commit")
				if err != nil {
					b.Fatal(err)
				}
				return sha
			}
			build := func(path, sha string) *sql.DB {
				db, err := openProjection(path, true)
				if err != nil {
					b.Fatal(err)
				}
				if err := ingestProjection(db, sha); err != nil {
					db.Close()
					b.Fatal(err)
				}
				return db
			}
			closeDB := func(db *sql.DB) {
				if err := db.Close(); err != nil {
					b.Fatal(err)
				}
			}
			read := func(db *sql.DB, sha string) []byte {
				packet, err := projectionContext(db, sha, root, 2)
				if err != nil {
					b.Fatal(err)
				}
				return packet
			}
			closeDB(build(path, pin()))
			sqlRead := func(path string) []byte {
				sha := pin()
				db, err := openProjection(path, false)
				if err != nil {
					b.Fatal(err)
				}
				defer closeDB(db)
				return read(db, sha)
			}
			cleanup := func(b *testing.B, dest string) {
				b.StopTimer()
				if err := os.Remove(dest); err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
			}
			gitRead := func() []byte { return evalRun(b, "context", "HEAD", root, "2", "65536") }
			if !bytes.Equal(sqlRead(path), gitRead()) {
				b.Fatal("benchmark candidates disagree")
			}
			stat, err := os.Stat(path)
			if err != nil {
				b.Fatal(err)
			}
			b.Run("git", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					gitRead()
				}
			})
			b.Run("reopen", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					sqlRead(path)
				}
				b.ReportMetric(float64(stat.Size()), "index-B")
			})
			b.Run("build", func(b *testing.B) {
				dest := filepath.Join(dir, "rebuilt.db")
				b.ReportAllocs()
				for b.Loop() {
					closeDB(build(dest, pin()))
					cleanup(b, dest)
				}
			})
			b.Run("git-ten", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					for range 10 {
						gitRead()
					}
				}
			})
			for _, session := range []struct {
				name  string
				reads int
			}{{"cold-one", 1}, {"cold-ten", 10}} {
				b.Run(session.name, func(b *testing.B) {
					dest := filepath.Join(dir, "session.db")
					b.ReportAllocs()
					for b.Loop() {
						sha := pin()
						db := build(dest, sha)
						read(db, sha)
						closeDB(db)
						for i := 1; i < session.reads; i++ {
							sqlRead(dest)
						}
						cleanup(b, dest)
					}
				})
			}
		})
	}
}

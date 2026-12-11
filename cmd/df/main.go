package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

const namespace = "design-first-review-v1"

type record struct {
	Roadmap    *roadmap          `json:"roadmap,omitempty"`
	Experiment *experimentResult `json:"experiment,omitempty"`
	Version    int               `json:"version"`
	ID         string            `json:"id"`
	Kind       string            `json:"kind"`
	Text       string            `json:"text"`
	Refs       []string          `json:"refs,omitempty"`
	Body       string            `json:"body,omitempty"`
	Provides   string            `json:"provides,omitempty"`
	Requires   string            `json:"requires,omitempty"`
	Source     *researchSource   `json:"source,omitempty"`
	Claim      *researchClaim    `json:"claim,omitempty"`
}

type snapshot struct {
	digest  string
	records []record
	paths   map[string]string
	blobs   map[string]string
}

type manifest struct {
	Version int    `json:"version"`
	Purpose string `json:"purpose"`
	Project string `json:"project"`
	Package string `json:"package"`
	Base    string `json:"base"`
	Digest  string `json:"digest"`
	Policy  string `json:"policy"`
}

type policy struct {
	Project        string `json:"project"`
	Package        string `json:"package"`
	Author         string `json:"author"`
	Reviewer       string `json:"reviewer"`
	AllowedSigners string `json:"allowed_signers"`
	signers        []byte
}

func command(input []byte, name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	cmd.Stdin = bytes.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

func git(args ...string) ([]byte, error) {
	return command(nil, "git", append([]string{"--no-replace-objects"}, args...)...)
}

func resolve(ref, kind string) (string, error) {
	out, err := git("rev-parse", "--verify", "--end-of-options", ref+"^{"+kind+"}")
	return strings.TrimSpace(string(out)), err
}

func scanJSON(d *json.Decoder) error {
	token, err := d.Token()
	if err != nil {
		return err
	}
	switch token {
	case json.Delim('{'):
		keys := map[string]bool{}
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return err
			}
			name := key.(string)
			if keys[name] {
				return fmt.Errorf("duplicate JSON key %q", name)
			}
			keys[name] = true
			if err := scanJSON(d); err != nil {
				return err
			}
		}
	case json.Delim('['):
		for d.More() {
			if err := scanJSON(d); err != nil {
				return err
			}
		}
	default:
		return nil
	}
	_, err = d.Token()
	return err
}

func decode(data []byte, dst any) error {
	if !utf8.Valid(data) {
		return fmt.Errorf("invalid UTF-8")
	}
	tokens := json.NewDecoder(bytes.NewReader(data))
	tokens.UseNumber()
	if err := scanJSON(tokens); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return fmt.Errorf("expected one JSON value")
	}
	return nil
}

func readSnapshot(tree string) (snapshot, error) {
	result := snapshot{paths: make(map[string]string), blobs: make(map[string]string)}
	ids := map[string]record{}
	hash := sha256.New()
	err := forEachSnapshotBlob(tree, func(blob treeBlob, data []byte) error {
		name := blob.name
		result.blobs[name] = blob.oid
		fmt.Fprintf(hash, "%d:%s %s %x\n", len(name), name, governedFileMode, sha256.Sum256(data))
		switch {
		case path.Ext(name) == ".md":
			if !utf8.Valid(data) {
				return fmt.Errorf("%s: invalid UTF-8", name)
			}
		case path.Ext(name) == ".json":
			var item record
			if err := decode(data, &item); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			if err := validateRecord(name, item); err != nil {
				return err
			}
			if _, found := ids[item.ID]; found {
				return fmt.Errorf("duplicate ID %s", item.ID)
			}
			result.paths[item.ID] = name
			ids[item.ID] = item
			result.records = append(result.records, item)
		default:
			return fmt.Errorf("unsupported governed file %s", name)
		}
		return nil
	})
	if err != nil {
		return result, err
	}
	if len(result.records) == 0 {
		return result, fmt.Errorf("snapshot has no records")
	}
	slices.SortFunc(result.records, func(a, b record) int { return strings.Compare(a.ID, b.ID) })
	for _, item := range result.records {
		if item.Body != "" && (result.blobs[item.Body] == "" || path.Ext(item.Body) != ".md") {
			return result, fmt.Errorf("%s: missing Markdown body", item.ID)
		}
		if item.Roadmap != nil {
			if err := checkRoadmap(item, result, ids); err != nil {
				return result, fmt.Errorf("%s: %w", item.ID, err)
			}
		}
		if err := validateCitations(item, ids); err != nil {
			return result, err
		}
		compatible := item.Requires == ""
		for _, ref := range item.Refs {
			target, found := ids[ref]
			if !found {
				return result, fmt.Errorf("%s: missing reference %s", item.ID, ref)
			}
			if item.Requires != "" && target.Provides == item.Requires {
				compatible = true
			}
		}
		if !compatible {
			return result, fmt.Errorf("%s: incompatible interface %s", item.ID, item.Requires)
		}
	}
	if err := validateRevisions(result.records, ids); err != nil {
		return result, err
	}
	result.digest = fmt.Sprintf("%x", hash.Sum(nil))
	return result, nil
}

func validateRecord(name string, item record) error {
	if item.Kind == "" || !strings.HasPrefix(item.ID, item.Kind+"-") || item.ID == item.Kind+"-" || strings.TrimSpace(item.Text) == "" {
		return fmt.Errorf("%s: invalid record header", name)
	}
	if item.Roadmap != nil || item.Kind == "roadmap" {
		if item.Kind != "roadmap" || item.Version != 2 || item.Roadmap == nil || item.Claim != nil || item.Source != nil || item.Experiment != nil {
			return fmt.Errorf("%s: invalid roadmap header", name)
		}
		return nil
	}
	if item.Experiment != nil || item.Kind == "experiment" {
		return validateExperiment(item)
	}
	if item.Version == 2 {
		return validateResearch(name, item)
	}
	if item.Version != 1 || item.Source != nil || item.Claim != nil {
		return fmt.Errorf("%s: unsupported record version or research fields", name)
	}
	switch item.Kind {
	case "requirement", "evidence", "proposal", "review", "decision", "interface", "subsystem":
		return nil
	default:
		return fmt.Errorf("%s: unsupported record kind %s", name, item.Kind)
	}
}

func validateRevisions(records []record, ids map[string]record) error {
	visiting := map[string]bool{}
	done := map[string]bool{}
	var visit func(record) error
	visit = func(item record) error {
		if visiting[item.ID] {
			return fmt.Errorf("revision cycle at %s", item.ID)
		}
		if done[item.ID] {
			return nil
		}
		visiting[item.ID] = true
		for _, ref := range item.Refs {
			if target := ids[ref]; target.Kind == item.Kind && (item.Kind == "proposal" || item.Kind == "decision") {
				if err := visit(target); err != nil {
					return err
				}
			}
		}
		delete(visiting, item.ID)
		done[item.ID] = true
		return nil
	}
	for _, item := range records {
		if err := visit(item); err != nil {
			return err
		}
	}
	return nil
}

func encode(item any) ([]byte, error) {
	data, err := json.MarshalIndent(item, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func readTrust(policyPath string) (policy, string, error) {
	var trust policy
	data, err := os.ReadFile(policyPath)
	if err != nil {
		return trust, "", err
	}
	if err := decode(data, &trust); err != nil {
		return trust, "", err
	}
	if trust.Project == "" || trust.Package == "" || trust.Author == "" || trust.Reviewer == "" ||
		trust.Author == trust.Reviewer || trust.AllowedSigners == "" {
		return trust, "", fmt.Errorf("trusted policy must assign a distinct reviewer")
	}
	signerPath := trust.AllowedSigners
	if !filepath.IsAbs(signerPath) {
		signerPath = filepath.Join(filepath.Dir(policyPath), signerPath)
	}
	trust.signers, err = os.ReadFile(signerPath)
	if err != nil {
		return trust, "", err
	}
	policyHash := sha256.New()
	fmt.Fprintf(policyHash, "%d:", len(data))
	policyHash.Write(data)
	policyHash.Write(trust.signers)
	return trust, fmt.Sprintf("%x", policyHash.Sum(nil)), nil
}

func review(baseRef, headRef, policyPath string) (manifest, policy, snapshot, error) {
	var approval manifest
	var trust policy
	var records snapshot
	trust, hash, err := readTrust(policyPath)
	if err != nil {
		return approval, trust, records, err
	}
	base, err := resolve(baseRef, "commit")
	if err != nil {
		return approval, trust, records, err
	}
	head, err := resolve(headRef, "commit")
	if err != nil {
		return approval, trust, records, err
	}
	merged, err := git("merge-tree", "--write-tree", base, head)
	if err != nil {
		return approval, trust, records, err
	}
	tree, err := resolve(strings.TrimSpace(string(merged)), "tree")
	if err != nil {
		return approval, trust, records, err
	}
	records, err = readSnapshot(tree)
	if err != nil {
		return approval, trust, records, err
	}
	approval = manifest{1, "design-handoff", trust.Project, trust.Package, base, records.digest, hash}
	return approval, trust, records, nil
}

func verifyApproval(data []byte, trust policy, signature string) error {
	return verifySignature(data, trust, signature, namespace)
}

func verifySignature(data []byte, trust policy, signature, purpose string) error {
	dir, err := os.MkdirTemp("", "df-verify-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	signers := path.Join(dir, "allowed_signers")
	if err := os.WriteFile(signers, trust.signers, 0600); err != nil {
		return err
	}
	if _, err := command(data, "ssh-keygen", "-Y", "verify", "-f", signers, "-I", trust.Reviewer, "-n", purpose, "-s", signature); err != nil {
		return fmt.Errorf("approval verification failed: %w", err)
	}
	return nil
}

func verifiedMerge(integrated, expectedBase, expectedHead, policyPath, signature string) (manifest, snapshot, error) {
	line, err := git("rev-list", "--parents", "-n", "1", integrated)
	if err != nil {
		return manifest{}, snapshot{}, err
	}
	parents := strings.Fields(string(line))
	if len(parents) != 3 {
		return manifest{}, snapshot{}, fmt.Errorf("integrated baseline must be a two-parent merge commit")
	}

	if expectedBase != "" && (parents[1] != expectedBase || parents[2] != expectedHead) {
		return manifest{}, snapshot{}, fmt.Errorf("candidate parents differ from the expected target and proposal")
	}

	approval, trust, approved, err := review(parents[1], parents[2], policyPath)
	if err != nil {
		return manifest{}, snapshot{}, err
	}
	data, err := encode(approval)
	if err != nil {
		return manifest{}, snapshot{}, err
	}
	if err := verifyApproval(data, trust, signature); err != nil {
		return manifest{}, snapshot{}, err
	}
	landed, err := readSnapshot(integrated)
	if err != nil {
		return manifest{}, snapshot{}, err
	}
	if landed.digest != approved.digest {
		return manifest{}, snapshot{}, fmt.Errorf("integrated content differs from the approved candidate")
	}
	return approval, landed, nil
}

// CI supplies the candidate object and both expected parents independently.
func checkMerge(baseRef, headRef, mergeRef, policyPath, signature string) ([]byte, error) {
	base, err := resolve(baseRef, "commit")
	if err != nil {
		return nil, err
	}
	head, err := resolve(headRef, "commit")
	if err != nil {
		return nil, err
	}
	merge, err := resolve(mergeRef, "commit")
	if err != nil {
		return nil, err
	}
	approval, _, err := verifiedMerge(merge, base, head, policyPath, signature)
	if err != nil {
		return nil, err
	}
	return encode(struct {
		Merge    string   `json:"merge"`
		Head     string   `json:"head"`
		Approval manifest `json:"approval"`
	}{merge, head, approval})
}

type approvedBaseline struct {
	approval manifest
	snapshot snapshot
	revision string
}

func loadApprovedBaseline(integratedRef, currentRef, policyPath, signature string) (approvedBaseline, error) {
	integrated, err := resolve(integratedRef, "commit")
	if err != nil {
		return approvedBaseline{}, err
	}
	current, err := resolve(currentRef, "commit")
	if err != nil {
		return approvedBaseline{}, err
	}
	approval, landed, err := verifiedMerge(integrated, "", "", policyPath, signature)
	if err != nil {
		return approvedBaseline{}, err
	}
	history, err := git("rev-list", "--first-parent", current)
	if err != nil {
		return approvedBaseline{}, err
	}
	if !slices.Contains(strings.Fields(string(history)), integrated) {
		return approvedBaseline{}, fmt.Errorf("integrated baseline is absent from the current target's first-parent history")
	}
	tip, err := readSnapshot(current)
	if err != nil {
		return approvedBaseline{}, err
	}
	if tip.digest != landed.digest {
		return approvedBaseline{}, fmt.Errorf("current target design has changed since approval")
	}
	return approvedBaseline{approval, tip, current}, nil
}

func currentBaseline(integratedRef, currentRef, policyPath, signature string) ([]byte, error) {
	b, err := loadApprovedBaseline(integratedRef, currentRef, policyPath, signature)
	if err != nil {
		return nil, err
	}
	return exportHandoff(b.approval, b.snapshot)
}

func exportHandoff(approval manifest, records snapshot) ([]byte, error) {
	return encode(struct {
		Approval manifest `json:"approval"`
		Records  []record `json:"records"`
	}{approval, records.records})
}

func run(args []string) ([]byte, error) {
	switch {
	case len(args) > 0 && args[0] == "roadmap":
		return roadmapCommand(args[1:], os.Stdin)
	case len(args) == 1 && args[0] == "version":
		return buildVersion()
	case len(args) >= 3 && args[0] == "project" && args[1] == "ingest":
		return ingestProject(args[2:])
	case len(args) > 0 && args[0] == "extension":
		return runExtension(args[1:])
	case len(args) == 3 && args[0] == "migrate" && args[1] == "evidence":
		return migrateEvidence(args[2])
	case len(args) > 0 && args[0] == "retrieve":
		return runRetrieve(args[1:])
	case len(args) > 0 && args[0] == "impact":
		return runImpact(args[1:])
	case len(args) == 5 && args[0] == "context":
		return reviewContext(args[1:])
	case len(args) == 1 && args[0] == "experiment-worker":
		return experimentWorker(os.Stdin)
	case len(args) > 0 && args[0] == "experiment":
		return runExperiment(args[1:])
	case len(args) == 1 && args[0] == "doctor":
		return doctor()
	case len(args) > 0 && args[0] == "panel":
		return runPanel(args[1:], os.Stdin)
	case len(args) > 0 && args[0] == "hook":
		return hostHook(args[1:], os.Stdin)
	case len(args) > 0 && args[0] == "workflow":
		return workflow(args[1:])
	case (len(args) == 4 || len(args) == 5) && args[0] == "graph":
		return runGraph(args[1:])
	case len(args) == 2 && args[0] == "validate":
		tree, err := resolve(args[1], "tree")
		if err != nil {
			return nil, err
		}
		records, err := readSnapshot(tree)
		if err != nil {
			return nil, err
		}
		return encode(records.records)
	case len(args) == 4 && args[0] == "review", len(args) == 5 && args[0] == "handoff":
		approval, trust, records, err := review(args[1], args[2], args[3])
		if err != nil {
			return nil, err
		}
		data, err := encode(approval)
		if err != nil || args[0] == "review" {
			return data, err
		}
		if err := verifyApproval(data, trust, args[4]); err != nil {
			return nil, err
		}
		return exportHandoff(approval, records)
	case len(args) == 6 && args[0] == "check-merge":
		return checkMerge(args[1], args[2], args[3], args[4], args[5])
	case len(args) == 5 && args[0] == "baseline":
		return currentBaseline(args[1], args[2], args[3], args[4])
	default:
		return nil, fmt.Errorf("usage: df roadmap <action> | df version | df project ingest REV [FILE ...] | df extension <action> | df migrate evidence REV | df retrieve <view> ... | df impact BASE HEAD [RECORD] | df experiment <action> | df doctor | df panel <action> | df context REV ID DEPTH MAX_BYTES | df hook <event> | df check-merge BASE HEAD MERGE TRUST.json APPROVAL.sig | df workflow <action> | df validate REV | df review BASE HEAD TRUST.json | df handoff BASE HEAD TRUST.json APPROVAL.sig | df baseline INTEGRATED CURRENT TRUST.json APPROVAL.sig | df graph REV ID incoming|outgoing [DEPTH]")
	}
}

func main() {
	out, err := run(os.Args[1:])
	if err == nil {
		_, err = os.Stdout.Write(out)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

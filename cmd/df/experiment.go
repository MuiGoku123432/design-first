package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

const experimentMethod = "graph-reachability-v1"
const experimentNamespace = "design-first-experiment-v1"
const experimentBytes = 1 << 20
const experimentSeconds = 10
const experimentUsage = "usage: df experiment plan REV DECISION TARGET MAX_HOPS TRUST.json | df experiment run PLAN.json TRUST.json PLAN.sig"

// The signature covers every field, including the exact executable and input.
type experimentPlan struct {
	Method   string `json:"method"`
	Project  string `json:"project"`
	Package  string `json:"package"`
	Reviewer string `json:"reviewer"`
	Policy   string `json:"policy_sha256"`
	Revision string `json:"revision"`
	Decision string `json:"decision"`
	Target   string `json:"target"`
	MaxHops  int    `json:"max_hops"`
	Timeout  int    `json:"timeout_seconds"`
	Input    string `json:"input_sha256"`
	Runner   string `json:"runner_sha256"`
}

type experimentResult struct {
	Plan          experimentPlan   `json:"plan"`
	Authorization string           `json:"plan_sha256"`
	Platform      string           `json:"platform"`
	Completed     string           `json:"completed_at"`
	Measurement   reachMeasurement `json:"measurement"`
}

type reachInput struct {
	Root   string              `json:"root"`
	Target string              `json:"target"`
	Limit  int                 `json:"limit"`
	Links  map[string][]string `json:"links"`
}

type reachMeasurement struct {
	Reached bool     `json:"reached"`
	Path    []string `json:"path,omitempty"`
}

func experimentHash(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func runnerHash() (string, error) {
	f, err := os.Open("/proc/self/exe")
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func prepareExperiment(rev, decision, target string, limit int, trust policy, policyHash string) (experimentPlan, []byte, error) {
	var plan experimentPlan
	if limit < 0 || limit > 32 {
		return plan, nil, fmt.Errorf("max hops must be between 0 and 32")
	}
	revision, err := resolve(rev, "commit")
	if err != nil {
		return plan, nil, err
	}
	snap, err := readSnapshot(revision)
	if err != nil {
		return plan, nil, err
	}
	if !strings.HasPrefix(decision, "decision-") || snap.paths[decision] == "" || snap.paths[target] == "" || decision == target {
		return plan, nil, fmt.Errorf("choose a decision and a distinct existing target at this revision")
	}
	input := reachInput{decision, target, limit, make(map[string][]string, len(snap.records))}
	for _, r := range snap.records {
		var links []string
		for _, edge := range recordEdges(r) {
			links = append(links, edge.To)
		}
		slices.Sort(links)
		input.Links[r.ID] = slices.Compact(links)
	}
	data, err := encode(input)
	if err != nil {
		return plan, nil, err
	}
	if len(data) > experimentBytes {
		return plan, nil, fmt.Errorf("experiment graph exceeds %d bytes", experimentBytes)
	}
	binary, err := runnerHash()
	if err != nil {
		return plan, nil, err
	}
	plan = experimentPlan{experimentMethod, trust.Project, trust.Package, trust.Reviewer, policyHash, revision, decision, target, limit, experimentSeconds, experimentHash(data), binary}
	return plan, data, nil
}

// Breadth-first search with sorted neighbors yields a reproducible shortest witness.
func measureReachability(input reachInput) reachMeasurement {
	parents := map[string]string{input.Root: ""}
	frontier := []string{input.Root}
	for depth := 0; depth < input.Limit && len(frontier) > 0; depth++ {
		var next []string
		for _, from := range frontier {
			for _, to := range input.Links[from] {
				if _, seen := parents[to]; seen {
					continue
				}
				parents[to] = from
				if to == input.Target {
					path := []string{to}
					for from != input.Root {
						path = append(path, from)
						from = parents[from]
					}
					path = append(path, input.Root)
					slices.Reverse(path)
					return reachMeasurement{true, path}
				}
				next = append(next, to)
			}
		}
		frontier = next
	}
	return reachMeasurement{}
}

func experimentWorker(r io.Reader) ([]byte, error) {
	data, err := limitedInput(r, experimentBytes)
	if err != nil {
		return nil, err
	}
	var input reachInput
	if err := decode(data, &input); err != nil {
		return nil, err
	}
	if input.Limit < 0 || input.Limit > 32 || input.Root == "" || input.Target == "" || input.Root == input.Target {
		return nil, fmt.Errorf("invalid experiment input")
	}
	return encode(measureReachability(input))
}

func isolatedMeasurement(data []byte) (reachMeasurement, error) {
	var measured reachMeasurement
	if runtime.GOOS != "linux" {
		return measured, fmt.Errorf("experiment execution requires Linux and Bubblewrap")
	}
	exe, err := os.Open("/proc/self/exe")
	if err != nil {
		return measured, err
	}
	defer exe.Close()
	ctx, cancel := context.WithTimeout(context.Background(), experimentSeconds*time.Second)
	defer cancel()
	// Start with an empty mount namespace. The worker reads its graph from stdin.
	args := []string{"--unshare-all", "--unshare-user", "--disable-userns", "--die-with-parent", "--new-session", "--cap-drop", "ALL", "--clearenv", "--ro-bind-fd", "3", "/df"}
	// Preserve distro library layouts, including multiarch symlinks under /lib.
	for _, dir := range []string{"/usr/lib", "/usr/lib64", "/lib", "/lib64"} {
		if _, err := os.Stat(dir); err == nil {
			args = append(args, "--ro-bind", dir, dir)
		} else if !errors.Is(err, os.ErrNotExist) {
			return measured, err
		}
	}
	args = append(args, "--tmpfs", "/work", "--chdir", "/work", "--", "/df", "experiment-worker")
	cmd := exec.CommandContext(ctx, "/usr/bin/bwrap", args...)
	cmd.ExtraFiles = []*os.File{exe}
	cmd.Env = []string{}
	cmd.Stdin = bytes.NewReader(data)
	cmd.WaitDelay = time.Second
	output, err := cmd.Output()
	if ctx.Err() != nil {
		return measured, fmt.Errorf("experiment exceeded %d seconds", experimentSeconds)
	}
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return measured, fmt.Errorf("isolated worker failed: %w: %s", err, strings.TrimSpace(string(exit.Stderr)))
		}
		return measured, fmt.Errorf("start isolated worker: %w", err)
	}
	if err := decode(output, &measured); err != nil {
		return measured, err
	}
	return measured, nil
}

func runExperiment(args []string) ([]byte, error) {
	if len(args) == 6 && args[0] == "plan" {
		hops, err := strconv.Atoi(args[4])
		if err != nil {
			return nil, fmt.Errorf("invalid max hops: %w", err)
		}
		trust, hash, err := readTrust(args[5])
		if err != nil {
			return nil, err
		}
		plan, _, err := prepareExperiment(args[1], args[2], args[3], hops, trust, hash)
		if err != nil {
			return nil, err
		}
		return encode(plan)
	}
	if len(args) != 4 || args[0] != "run" {
		return nil, errors.New(experimentUsage)
	}
	planFile, err := os.Open(args[1])
	if err != nil {
		return nil, err
	}
	defer planFile.Close()
	signed, err := limitedInput(planFile, 32<<10)
	if err != nil {
		return nil, err
	}
	trust, policyHash, err := readTrust(args[2])
	if err != nil {
		return nil, err
	}
	if err := verifySignature(signed, trust, args[3], experimentNamespace); err != nil {
		return nil, err
	}
	var supplied experimentPlan
	if err := decode(signed, &supplied); err != nil {
		return nil, err
	}
	plan, input, err := prepareExperiment(supplied.Revision, supplied.Decision, supplied.Target, supplied.MaxHops, trust, policyHash)
	if err != nil {
		return nil, err
	}
	canonical, err := encode(plan)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(canonical, signed) {
		return nil, fmt.Errorf("signed plan differs from the pinned inputs, policy, or runner")
	}
	measured, err := isolatedMeasurement(input)
	if err != nil {
		return nil, err
	}
	result := experimentResult{plan, experimentHash(signed), runtime.GOOS + "/" + runtime.GOARCH + " bubblewrap", time.Now().UTC().Format(time.RFC3339Nano), measured}
	rec, err := result.asRecord()
	if err != nil {
		return nil, err
	}
	return encode(rec)
}

func (e experimentResult) asRecord() (record, error) {
	data, err := encode(e)
	if err != nil {
		return record{}, err
	}
	observation := fmt.Sprintf("%s did not reach %s within %d hops.", e.Plan.Decision, e.Plan.Target, e.Plan.MaxHops)
	if e.Measurement.Reached {
		observation = fmt.Sprintf("%s reached %s in %d hops.", e.Plan.Decision, e.Plan.Target, len(e.Measurement.Path)-1)
	}
	return record{Version: 2, Kind: "experiment", ID: "experiment-" + experimentHash(data), Text: observation, Refs: []string{e.Plan.Decision, e.Plan.Target}, Experiment: &e}, nil
}

func validateExperiment(r record) error {
	e := r.Experiment
	if e == nil || r.Version != 2 || r.Kind != "experiment" || r.Source != nil || r.Claim != nil {
		return fmt.Errorf("invalid experiment record fields")
	}
	p := e.Plan
	if p.Method != experimentMethod || p.Timeout != experimentSeconds || p.MaxHops < 0 || p.MaxHops > 32 || p.Project == "" || p.Package == "" || p.Reviewer == "" || !strings.HasPrefix(p.Decision, "decision-") || p.Target == "" || p.Target == p.Decision {
		return fmt.Errorf("invalid experiment scope")
	}
	if (len(p.Revision) != 40 && len(p.Revision) != 64) || strings.Trim(p.Revision, "0123456789abcdef") != "" {
		return fmt.Errorf("invalid experiment revision")
	}
	for _, hex := range []string{p.Policy, p.Input, p.Runner} {
		if len(hex) != 64 || strings.Trim(hex, "0123456789abcdef") != "" {
			return fmt.Errorf("invalid experiment digest")
		}
	}
	if _, err := time.Parse(time.RFC3339Nano, e.Completed); err != nil || !strings.HasPrefix(e.Platform, "linux/") {
		return fmt.Errorf("invalid experiment time or platform")
	}
	canonical, err := encode(p)
	if err != nil {
		return err
	}
	path := e.Measurement.Path
	if e.Authorization != experimentHash(canonical) || e.Measurement.Reached != (len(path) > 0) {
		return fmt.Errorf("inconsistent experiment measurement")
	}
	if len(path) > 0 && (len(path) < 2 || len(path) > p.MaxHops+1 || path[0] != p.Decision || path[len(path)-1] != p.Target) {
		return fmt.Errorf("invalid measured path")
	}
	expected, err := e.asRecord()
	if err != nil {
		return err
	}
	if r.ID != expected.ID || r.Text != expected.Text || !slices.Equal(r.Refs, expected.Refs) {
		return fmt.Errorf("experiment ID, summary, or links do not match the receipt")
	}
	return nil
}

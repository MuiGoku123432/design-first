package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestReachabilityEvidence(t *testing.T) {
	in := reachInput{"decision-one", "source-one", 2, map[string][]string{
		"decision-one": {"claim-a", "claim-b"}, "claim-a": {"decision-one", "source-one"}, "claim-b": {"source-one"}, "source-one": {},
	}}
	data, err := encode(in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := experimentWorker(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	var measured reachMeasurement
	if err = json.Unmarshal(out, &measured); err != nil {
		t.Fatal(err)
	}
	if !measured.Reached || !slices.Equal(measured.Path, []string{"decision-one", "claim-a", "source-one"}) {
		t.Fatalf("wrong shortest path: %s", out)
	}
	digest := strings.Repeat("a", 64)
	for _, depth := range []int{0, 1, 2} {
		in.Limit = depth
		plan := experimentPlan{experimentMethod, "p", "pkg", "reviewer", digest, strings.Repeat("b", 40), in.Root, in.Target, depth, experimentSeconds, digest, digest}
		b, err := encode(plan)
		if err != nil {
			t.Fatal(err)
		}
		m := measureReachability(in)
		if m.Reached != (depth == 2) {
			t.Fatalf("wrong result at depth %d: %+v", depth, m)
		}
		result := experimentResult{plan, experimentHash(b), "linux/amd64 bubblewrap", time.Unix(100, 0).UTC().Format(time.RFC3339Nano), m}
		r, err := result.asRecord()
		if err != nil {
			t.Fatal(err)
		}
		if err = validateRecord("receipt", r); err != nil {
			t.Fatal(err)
		}
		r.Refs[0] = "decision-elsewhere"
		if err = validateRecord("receipt", r); err == nil {
			t.Fatal("accepted changed evidence links")
		}
	}
}

func TestExperimentScopeAndSignature(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("experiment plans bind the running Linux executable")
	}
	initResearchFixture(t)
	dir := t.TempDir()
	key := filepath.Join(dir, "key")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("keygen: %s %v", out, err)
	}
	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "allowed"), append([]byte("tester "), pub...), 0600); err != nil {
		t.Fatal(err)
	}
	policyPath := filepath.Join(dir, "policy.json")
	trustJSON := []byte(`{"project":"sample","package":"evidence","author":"author","reviewer":"tester","allowed_signers":"allowed"}`)
	if err = os.WriteFile(policyPath, trustJSON, 0600); err != nil {
		t.Fatal(err)
	}
	planArgs := []string{"experiment", "plan", "HEAD", "decision-provision", "source-build-guide", "2", policyPath}
	data, err := run(planArgs)
	if err != nil {
		t.Fatal(err)
	}
	var p experimentPlan
	if err := decode(data, &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Revision) != 40 && len(p.Revision) != 64 {
		t.Fatalf("unresolved revision: %s", p.Revision)
	}
	// A later branch tip can compile a new plan. The first experiment always names its original commit.
	if _, err = git("commit", "--allow-empty", "-m", "next proposal"); err != nil {
		t.Fatal(err)
	}
	changed, err := run(planArgs)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(data, changed) {
		t.Fatal("moving a branch should change the approval")
	}
	planArgs[2] = p.Revision
	pinned, err := run(planArgs)
	if err != nil || !bytes.Equal(data, pinned) {
		t.Fatalf("old plan changed: %v", err)
	}
	planArgs[4] = "source-missing"
	if _, err = run(planArgs); err == nil {
		t.Fatal("compiled plan with missing target")
	}
	planFile := filepath.Join(dir, "plan.json")
	sign := func(payload []byte, purpose string) string {
		t.Helper()
		file := filepath.Join(t.TempDir(), "signed")
		if err := os.WriteFile(file, payload, 0600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("ssh-keygen", "-Y", "sign", "-f", key, "-n", purpose, file).CombinedOutput(); err != nil {
			t.Fatalf("sign: %s %v", out, err)
		}
		return file + ".sig"
	}
	if err = os.WriteFile(planFile, data, 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"experiment", "run", planFile, policyPath, sign(data, namespace)}
	if _, err := run(args); err == nil || !strings.Contains(err.Error(), "verification failed") {
		t.Fatalf("review signature accepted: %v", err)
	}
	args[4] = sign(data, experimentNamespace)
	if err = os.WriteFile(planFile, changed, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := run(args); err == nil || !strings.Contains(err.Error(), "verification failed") {
		t.Fatalf("modified signed plan accepted: %v", err)
	}
	// Even a properly signed plan cannot silently change the runner contract.
	p.Timeout++
	altered, err := encode(p)
	if err != nil {
		t.Fatal(err)
	}
	args[4] = sign(altered, experimentNamespace)
	if err = os.WriteFile(planFile, altered, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := run(args); err == nil || !strings.Contains(err.Error(), "signed plan differs") {
		t.Fatalf("unsupported isolation budget accepted: %v", err)
	}
}

package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/MuiGoku123432/design-first/sdk"
)

const extensionUsage = "usage: df extension verify LOCK | provide LOCK ID QUERY | handoff|assess LOCK ID MERGE TARGET TRUST.json SIGNATURE ROOT"

type installedExtension struct {
	pin sdk.Pin
	pkg sdk.Package
}

func readExtensionFile(root *os.Root, name string) ([]byte, error) {
	info, err := root.Stat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", name)
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return limitedInput(f, 1<<20)
}

func loadExtensions(path string) (map[string]installedExtension, sdk.Lock, error) {
	var lock sdk.Lock
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, lock, err
	}
	defer root.Close()
	data, err := readExtensionFile(root, filepath.Base(path))
	if err != nil {
		return nil, lock, err
	}
	if err = decode(data, &lock); err != nil {
		return nil, lock, err
	}
	if err = lock.Validate(); err != nil {
		return nil, lock, err
	}
	installed := make(map[string]installedExtension, len(lock.Extensions))
	for _, pin := range lock.Extensions {
		data, err := readExtensionFile(root, pin.ID+".json")
		if err != nil {
			return nil, lock, err
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) != pin.SHA256 {
			return nil, lock, fmt.Errorf("%s: package digest differs from lock", pin.ID)
		}
		var pkg sdk.Package
		if err := decode(data, &pkg); err != nil {
			return nil, lock, err
		}
		if err := pkg.Validate(pin); err != nil {
			return nil, lock, err
		}
		installed[pin.ID] = installedExtension{pin, pkg}
	}
	return installed, lock, nil
}

type extensionRecord struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Locator string `json:"locator"`
}

type executionPlan struct {
	Extension    sdk.Pin           `json:"extension"`
	Merge        string            `json:"merge"`
	Revision     string            `json:"revision"`
	Approval     manifest          `json:"approval"`
	Root         string            `json:"root"`
	Tasks        []extensionRecord `json:"tasks"`
	Checks       []extensionRecord `json:"checks"`
	Context      []extensionRecord `json:"context"`
	Dependencies []graphEdge       `json:"dependencies"`
}

func runExtension(args []string) ([]byte, error) {
	if len(args) < 2 {
		return nil, fmt.Errorf("%s", extensionUsage)
	}
	installed, lock, err := loadExtensions(args[1])
	if err != nil {
		return nil, err
	}
	if len(args) == 2 && args[0] == "verify" {
		return encode(lock)
	}
	if len(args) < 3 {
		return nil, fmt.Errorf("%s", extensionUsage)
	}
	ext, ok := installed[args[2]]
	if !ok {
		return nil, fmt.Errorf("extension %q is not locked", args[2])
	}
	switch {
	case args[0] == "provide" && len(args) == 4 && ext.pkg.Capability == sdk.Catalog:
		term := strings.ToLower(strings.TrimSpace(args[3]))
		if term == "" {
			return nil, fmt.Errorf("empty catalog query")
		}
		matches := []record{}
		for _, s := range ext.pkg.Catalog {
			if strings.Contains(strings.ToLower(s.ID+" "+s.Text+" "+s.Identifier), term) {
				matches = append(matches, record{Version: 2, Kind: "source", ID: s.ID, Text: s.Text, Source: &researchSource{Identifier: s.Identifier, Retrieved: s.Retrieved}})
			}
		}
		slices.SortFunc(matches, func(a, b record) int { return strings.Compare(a.ID, b.ID) })
		return encode(struct {
			Extension sdk.Pin  `json:"extension"`
			Sources   []record `json:"sources"`
		}{ext.pin, matches})
	case (args[0] == "handoff" || args[0] == "assess") && len(args) == 8 && ext.pkg.Capability == sdk.Handoff:
		merge, err := resolve(args[3], "commit")
		if err != nil {
			return nil, err
		}
		baseline, err := loadApprovedBaseline(merge, args[4], args[5], args[6])
		if err != nil {
			return nil, err
		}
		graph, err := walkGraph(baseline.snapshot, baseline.revision, args[7], "outgoing", -1)
		if err != nil {
			return nil, err
		}
		plan := executionPlan{ext.pin, merge, graph.Revision, baseline.approval, graph.Root, []extensionRecord{}, []extensionRecord{}, []extensionRecord{}, graph.Edges}
		for _, r := range graph.Nodes {
			entry := extensionRecord{r.ID, r.Text, graph.Revision + ":" + baseline.snapshot.paths[r.ID]}
			switch r.Kind {
			case "decision":
				plan.Tasks = append(plan.Tasks, entry)
			case "requirement":
				plan.Checks = append(plan.Checks, entry)
			default:
				plan.Context = append(plan.Context, entry)
			}
		}
		if len(plan.Tasks) == 0 {
			return nil, fmt.Errorf("handoff scope contains no decision")
		}
		if args[0] == "assess" {
			return assessDelivery(plan, ext.pkg.Checks)
		}
		return encode(plan)
	default:
		return nil, fmt.Errorf("%s (check the selected capability)", extensionUsage)
	}
}

// A receipt reports the declared artifact checks. A missing check remains visible.
type deliveryCheck struct {
	Requirement string `json:"requirement"`
	Path        string `json:"path,omitempty"`
	Expected    string `json:"expected,omitempty"`
	Actual      string `json:"actual,omitempty"`
	Status      string `json:"status"`
}

func assessDelivery(plan executionPlan, checks []sdk.FileCheck) ([]byte, error) {
	if len(checks) == 0 {
		return nil, fmt.Errorf("adapter has no declared delivery checks")
	}
	receipt := struct {
		Plan   executionPlan   `json:"plan"`
		Status string          `json:"status"`
		Checks []deliveryCheck `json:"checks"`
	}{plan, "passed", []deliveryCheck{}}
	if len(plan.Checks) == 0 {
		receipt.Status = "incomplete"
	}
	for _, requirement := range plan.Checks {
		covered := false
		for _, check := range checks {
			if check.Requirement != requirement.ID {
				continue
			}
			covered = true
			entry := deliveryCheck{Requirement: requirement.ID, Path: check.Path, Expected: check.Blob, Status: "missing"}
			data, err := git("--literal-pathspecs", "ls-tree", "--full-tree", "-z", plan.Revision, "--", check.Path)
			if err != nil {
				return nil, err
			}
			if len(data) > 0 {
				header, _, ok := strings.Cut(string(data), "\t")
				parts := strings.Fields(header)
				if !ok || len(parts) != 3 {
					return nil, fmt.Errorf("invalid ls-tree response")
				}
				entry.Actual = parts[2]
				entry.Status = "mismatch"
				if (parts[0] == "100644" || parts[0] == "100755") && entry.Actual == check.Blob {
					entry.Status = "passed"
				}
			}
			if entry.Status != "passed" {
				receipt.Status = "incomplete"
			}
			receipt.Checks = append(receipt.Checks, entry)
		}
		if !covered {
			receipt.Status = "incomplete"
			receipt.Checks = append(receipt.Checks, deliveryCheck{Requirement: requirement.ID, Status: "uncovered"})
		}
	}
	return encode(receipt)
}

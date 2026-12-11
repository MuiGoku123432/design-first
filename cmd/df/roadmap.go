package main

import (
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
)

// Phases are listed in a valid execution order. Independent phases may proceed
// in parallel. References on the enclosing record project the plan into Gonum.
type roadmap struct {
	Vision string         `json:"vision"`
	Phases []roadmapPhase `json:"phases"`
}
type roadmapPhase struct {
	ID           string            `json:"id"`
	Outcome      string            `json:"outcome"`
	VisionQuote  string            `json:"vision_quote"`
	DependsOn    []string          `json:"depends_on,omitempty"`
	Research     []roadmapQuestion `json:"research"`
	Deliverables []string          `json:"deliverables"`
	Checks       []string          `json:"checks"`
	Decision     string            `json:"decision,omitempty"`
	Results      []roadmapResult   `json:"results,omitempty"`
	Delivery     string            `json:"delivery,omitempty"`
}
type roadmapResult struct {
	Check    string `json:"check"`
	Evidence string `json:"evidence"`
}
type roadmapQuestion struct {
	Question string   `json:"question"`
	Findings []string `json:"findings,omitempty"`
}

var phaseID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

const roadmapUsage = "usage: df roadmap plan REV VISION_ID ROADMAP_ID [TRUSTED_PLANNER] | compose REV VISION_ID ROADMAP_ID < plan.json | revise REV ROADMAP_ID | status REV ROADMAP_ID | research REV ROADMAP_ID PHASE | implement MERGE TARGET TRUST.json SIGNATURE ROADMAP_ID PHASE"

func roadmapRefs(plan *roadmap) []string {
	refs := []string{plan.Vision}
	for _, p := range plan.Phases {
		for _, q := range p.Research {
			refs = append(refs, q.Findings...)
		}
		if p.Decision != "" {
			refs = append(refs, p.Decision)
		}
		if p.Delivery != "" {
			refs = append(refs, p.Delivery)
		}
		for _, r := range p.Results {
			refs = append(refs, r.Evidence)
		}
	}
	slices.Sort(refs)
	return slices.Compact(refs)
}
func recordIndex(s snapshot) map[string]record {
	m := make(map[string]record, len(s.records))
	for _, r := range s.records {
		m[r.ID] = r
	}
	return m
}

func visionBody(s snapshot, vision record) ([]byte, error) {
	if vision.Kind != "source" || vision.Body == "" || s.blobs[vision.Body] == "" {
		return nil, fmt.Errorf("vision must reference a source with a committed body; ingest the vision first")
	}
	return git("cat-file", "blob", s.blobs[vision.Body])
}
func checkRoadmap(r record, s snapshot, ids map[string]record) error {
	plan := r.Roadmap
	if plan == nil || len(plan.Phases) == 0 || len(plan.Phases) > 64 || !slices.Equal(r.Refs, roadmapRefs(plan)) {
		return fmt.Errorf("%s: expected 1..64 phases and canonical roadmap references", r.ID)
	}
	body, err := visionBody(s, ids[plan.Vision])
	if err != nil {
		return err
	}
	text := string(body)
	seen := map[string]bool{}
	decisions := map[string]bool{}
	for _, p := range plan.Phases {
		if !phaseID.MatchString(p.ID) || seen[p.ID] || strings.TrimSpace(p.Outcome) == "" || strings.TrimSpace(p.VisionQuote) == "" || !strings.Contains(text, p.VisionQuote) {
			return fmt.Errorf("%s: invalid or duplicate phase, missing outcome, or quote absent from vision", p.ID)
		}
		for i, dep := range p.DependsOn {
			if !seen[dep] || slices.Contains(p.DependsOn[:i], dep) {
				return fmt.Errorf("%s: dependency %q must occur once and precede this phase", p.ID, dep)
			}
		}
		seen[p.ID] = true
		if len(p.Research) == 0 || len(p.Deliverables) == 0 || len(p.Checks) == 0 {
			return fmt.Errorf("%s: supply research questions, deliverables and checks", p.ID)
		}
		for _, values := range [][]string{p.Deliverables, p.Checks} {
			for _, v := range values {
				if strings.TrimSpace(v) == "" {
					return fmt.Errorf("%s: empty deliverable or check", p.ID)
				}
			}
		}
		for i, check := range p.Checks {
			if slices.Contains(p.Checks[:i], check) {
				return fmt.Errorf("%s: duplicate acceptance check", p.ID)
			}
		}
		verified := map[string]bool{}
		for _, result := range p.Results {
			kind := ids[result.Evidence].Kind
			if verified[result.Check] || !slices.Contains(p.Checks, result.Check) || (kind != "evidence" && kind != "experiment") {
				return fmt.Errorf("%s: result must name a unique declared check and committed evidence", p.ID)
			}
			verified[result.Check] = true
		}
		for _, q := range p.Research {
			if strings.TrimSpace(q.Question) == "" {
				return fmt.Errorf("%s: empty research question", p.ID)
			}
			for _, id := range q.Findings {
				if ids[id].Kind != "claim" {
					return fmt.Errorf("%s: finding %q must be a claim", p.ID, id)
				}
			}
		}
		for _, id := range []string{p.Decision, p.Delivery} {
			if id != "" {
				if ids[id].Kind != "decision" || decisions[id] {
					return fmt.Errorf("%s: %q must be a distinct phase decision", p.ID, id)
				}
				decisions[id] = true
			}
		}
	}
	return nil
}

type phaseStatus struct {
	ID       string   `json:"id"`
	Outcome  string   `json:"outcome"`
	State    string   `json:"state"`
	Blockers []string `json:"blockers"`
}

func roadmapProgress(plan *roadmap, ids map[string]record) []phaseStatus {
	delivered := map[string]bool{}
	result := make([]phaseStatus, 0, len(plan.Phases))
	for _, p := range plan.Phases {
		st := phaseStatus{p.ID, p.Outcome, "ready_for_review", []string{}}
		for _, dep := range p.DependsOn {
			if !delivered[dep] {
				st.Blockers = append(st.Blockers, "await delivery of "+dep)
			}
		}
		decision := ids[p.Decision]
		if p.Decision == "" {
			st.Blockers = append(st.Blockers, "record the phase design decision")
		}
		for _, q := range p.Research {
			if len(q.Findings) == 0 {
				st.Blockers = append(st.Blockers, "research: "+q.Question)
			}
			for _, id := range q.Findings {
				supported := false
				for _, c := range ids[id].Claim.Citations {
					if c.Relation == "supported_by" {
						supported = true
						break
					}
				}
				if !supported {
					st.Blockers = append(st.Blockers, "record supporting evidence for "+id)
				}
				if p.Decision != "" && !slices.Contains(decision.Refs, id) {
					st.Blockers = append(st.Blockers, "link the phase decision to "+id)
				}
			}
		}
		if len(st.Blockers) > 0 {
			st.State = "open"
		} else if p.Delivery != "" {
			d := ids[p.Delivery]
			if !slices.Contains(d.Refs, p.Decision) {
				st.Blockers = append(st.Blockers, "link delivery decision to "+p.Decision)
			}
			for _, check := range p.Checks {
				supported := slices.ContainsFunc(p.Results, func(r roadmapResult) bool { return r.Check == check && slices.Contains(d.Refs, r.Evidence) })
				if !supported {
					st.Blockers = append(st.Blockers, "record delivery evidence for: "+check)
				}
			}
			if len(st.Blockers) > 0 {
				st.State = "open"
			} else {
				st.State = "delivery_recorded"
				delivered[p.ID] = true
			}
		}
		result = append(result, st)
	}
	return result
}

func roadmapCommand(args []string, input io.Reader) ([]byte, error) {
	if len(args) < 3 {
		return nil, fmt.Errorf("%s", roadmapUsage)
	}
	action := args[0]
	if action == "implement" {
		if len(args) != 7 {
			return nil, fmt.Errorf("%s", roadmapUsage)
		}
		b, err := loadApprovedBaseline(args[1], args[2], args[3], args[4])
		if err != nil {
			return nil, err
		}
		return phasePacket(b.snapshot, b.revision, args[5], args[6], &b.approval)
	}
	rev, err := resolve(args[1], "commit")
	if err != nil {
		return nil, err
	}
	snap, err := readSnapshot(rev)
	if err != nil {
		return nil, err
	}
	if action == "plan" || action == "compose" {
		return planVision(action, args[2:], input, snap, rev)
	}
	if action == "research" && len(args) == 4 {
		return phasePacket(snap, rev, args[2], args[3], nil)
	}
	if (action == "status" || action == "revise") && len(args) == 3 {
		ids := recordIndex(snap)
		p := ids[args[2]].Roadmap
		if p == nil {
			return nil, fmt.Errorf("unknown roadmap %q", args[2])
		}
		if action == "revise" {
			return encode(plannerReply{rev, args[2], p.Vision, ids[args[2]].Text, p.Phases})
		}
		return encode(struct {
			Revision string        `json:"revision"`
			Phases   []phaseStatus `json:"phases"`
		}{rev, roadmapProgress(p, ids)})
	}
	return nil, fmt.Errorf("%s", roadmapUsage)
}

func phasePacket(snap snapshot, revision, id, phase string, approval *manifest) ([]byte, error) {
	ids := recordIndex(snap)
	plan := ids[id].Roadmap
	if plan == nil {
		return nil, fmt.Errorf("unknown roadmap %q", id)
	}
	for i, p := range plan.Phases {
		if p.ID != phase {
			continue
		}
		status := roadmapProgress(plan, ids)[i]
		work := id + "/" + phase
		if approval == nil {
			questions := []string{}
			for _, q := range p.Research {
				questions = append(questions, q.Question)
			}
			criteria := fmt.Sprintf("Phase %s: %s\nVision (%s): %s\nResearch questions:\n%s\nAcceptance checks:\n%s\nReport cited evidence, counterexamples and unresolved gaps.", work, p.Outcome, plan.Vision, p.VisionQuote, strings.Join(questions, "\n"), strings.Join(p.Checks, "\n"))
			root := plan.Vision
			depth := 1
			if p.Decision != "" {
				root = p.Decision
				depth = 2
			}
			return encode(panelPlan{Revision: revision, Root: root, Criteria: criteria, Reviewers: []string{"researcher", "critic"}, Depth: depth, MaxBytes: 1 << 20, MaxSources: 64, Minutes: 45})
		}
		if approval.Package != work {
			return nil, fmt.Errorf("signed policy package must be %q", work)
		}
		if status.State != "ready_for_review" {
			return nil, fmt.Errorf("phase %s is %s: %v", phase, status.State, status.Blockers)
		}
		evidence, err := walkGraph(snap, revision, p.Decision, "outgoing", -1)
		if err != nil {
			return nil, err
		}
		locators := map[string]string{id: revision + ":" + snap.paths[id], plan.Vision: revision + ":" + snap.paths[plan.Vision]}
		for _, r := range evidence.Nodes {
			locators[r.ID] = revision + ":" + snap.paths[r.ID]
		}
		return encode(struct {
			Revision string            `json:"revision"`
			Approval manifest          `json:"approval"`
			Roadmap  string            `json:"roadmap"`
			Vision   string            `json:"vision"`
			Phase    roadmapPhase      `json:"phase"`
			Evidence graphResult       `json:"evidence"`
			Locators map[string]string `json:"locators"`
		}{revision, *approval, id, plan.Vision, p, evidence, locators})
	}
	return nil, fmt.Errorf("unknown phase %q", phase)
}

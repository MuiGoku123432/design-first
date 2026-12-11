# From a vision to phased delivery

Use the coding agent in your current session to turn a vision into a roadmap, or supply a trusted planner executable. Design First pins the source, checks the proposed phases, prepares research panels, and exports one reviewed phase for implementation. People judge the research, select a design, and authorize production work.

## Draft the roadmap

In the consuming repository, [ingest the committed vision](../README.md#ingest-an-existing-git-project), review the patch, and commit the records. Find the vision source ID with `design-first retrieve revision HEAD subsystem-project all VISION.md`. Use the ID from the hit whose Git locator matches the intended document.

```sh
ROADMAP=roadmap-studio
VISION=source-project-...  # replace with the actual source ID
design-first roadmap plan HEAD "$VISION" "$ROADMAP" > /tmp/planning-brief.json
```

Give this brief to the planning agent with any existing milestones you want preserved. Ask it to return the JSON described by `response_shape`. Each phase needs an outcome, a verbatim vision passage, open research questions, deliverables, and observable acceptance checks. List prerequisites first and reference their IDs in `depends_on`. Separate phases may share a prerequisite. The order and dependency structure express different things.

```sh
design-first roadmap compose HEAD "$VISION" "$ROADMAP" < /tmp/planner-response.json > /tmp/roadmap.json
cp /tmp/roadmap.json ".design/$ROADMAP.json"
git add -- ".design/$ROADMAP.json"
git commit -m "Propose a phased Studio roadmap"
design-first roadmap status HEAD "$ROADMAP"
```

With a trusted executable the brief and response travel over stdin and stdout in one command:

```sh
design-first roadmap plan HEAD "$VISION" "$ROADMAP" /absolute/path/to/planner > /tmp/roadmap.json
```

The executable runs with the caller’s OS permissions, in a temporary directory with PATH, a two-minute timeout and a 256 KiB output limit. It receives the vision text. Choose a planner whose data access and provider configuration you trust. The CLI itself makes no model request. Both paths validate the same response and emit a version-2 roadmap record. The response carries the input commit, roadmap ID and vision ID. For a reproducible result across branch movement, use the commit from the brief in the compose command. Review the proposal before adopting it.

## Research one phase

```sh
PHASE=reader  # replace with the ID chosen in your plan
design-first roadmap research HEAD "$ROADMAP" "$PHASE" > /tmp/phase-panel.json
design-first panel start studio-reader-r1 < /tmp/phase-panel.json
design-first panel packet studio-reader-r1 researcher
design-first panel packet studio-reader-r1 critic
```

The panel plan carries the pinned revision, phase outcome, questions and checks. It starts from the vision or the existing phase design decision. Defaults are two reviewers, 45 minutes, 64 source records and a 1 MiB packet. Adjust those settings before starting. Use the existing [review panel commands](../README.md#run-a-review-panel) to dispatch or collect findings and report disagreements. Run additional rounds when an open question could change the decision.

Record accepted research as claims with citations, and the selected design as a decision referencing those claims. Commit these records on the proposal branch. A panel report is input to that judgment. To attach the result, start with an editable copy of the roadmap:

```sh
design-first roadmap revise HEAD "$ROADMAP" > /tmp/revised-plan.json
```

In the relevant phase, set each `research[].findings` to the IDs of the claims that answer that question. Set `decision` to the phase’s design decision ID. Use `compose` with that JSON and review and commit the resulting record as above. `status` names the remaining blockers. A gap-only claim or a claim with only challenging citations keeps the phase open. Reviewers determine whether supporting evidence is sufficient and whether contrary evidence has been addressed.

## Implement and verify each phase

Update the installed CLI and any consumer workflow pin to a framework revision containing roadmap support before reviewing these records.

Use the normal [signed review and merge flow](../README.md#try-the-sample-review), with the trusted policy’s `package` set to the exact `ROADMAP_ID/PHASE_ID`. After integration, export the work order:

```sh
design-first roadmap implement "$MERGE" main "$POLICY" "$SIGNATURE" "$ROADMAP" "$PHASE" > /tmp/phase-handoff.json
```

The handoff contains the signed manifest, pinned target, scoped decision and evidence graph, Git locators, deliverables, and acceptance checks. It requires a fresh approved baseline, a phase decision referencing the cited findings for every question, and recorded delivery for every prerequisite. The implementation agent can consume this file after you authorize work. A sibling phase requires its own phase-scoped approval.

After running the acceptance checks, commit evidence or experiment records with the results. Record a distinct delivery decision referencing the phase design and its delivery evidence. In the editable roadmap, set `delivery` to that decision ID and attach each result by the exact declared check text:

```json
"results": [
  {"check": "Known probe matches after reopening", "evidence": "evidence-reader-reopen"}
]
```

Recompose and commit the roadmap. `delivery_recorded` means the declared checks have linked evidence and a delivery decision. The reviewer decides whether the measurements justify acceptance. Research can proceed independently where useful. A dependent implementation handoff rechecks these links against its own signed snapshot. Revisions to a governed input trigger the ordinary signature freshness rules.

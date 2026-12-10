# Design First

**Status:** Revision 0 is the review baseline. The maintainer approved the Stage 1 direction with Go for the CLI and host hooks in Stage 3. The [kickoff review](reports/Design%20First%20kickoff%20review.md) records the original options and acceptance criteria.

Design First is a local-first harness for agent-assisted research, engineering design, and iterative human review. It takes a project from an open question through evidence gathering, competing concepts, experiments, and an approved design. It hands a pinned specification to an implementation agent and can reopen the design when implementation exposes new evidence.

The design combines divergent and convergent exploration, systems engineering trade studies and technical reviews, risk-driven experimentation, and persistent agent context. A design round measures progress against the project's requirements and the user's feedback. Teams can run further rounds for as long as the design needs refinement.

Planning source: [Design First Plugin Planning](chatgpt-conversation://6b121c1b-07a4-83ea-bfa3-ac0d51ed4a3c).

## 1. Codex kickoff

**Your first assignment is a research and design review of this document in the destination repository. Read this entire document and applicable repository instructions before starting.**

1. Inspect the repository structure, conventions, existing code, dependencies, build tooling, CI, permissions, and related design records. If the repository is empty, record that and identify the decisions needed to bootstrap it. Build the review against the inspected commit and disclose any working-tree changes that affect your conclusions.
2. Research the options material to the first usable slice. Consult primary documentation for candidate runtimes, Git integration, host hooks and permission controls, and local persistence. Verify capability and version assumptions against current documentation. Compare the proposed architecture against a skills-and-files approach and a modular CLI. Treat graph products as candidates for a later controlled evaluation. Cite precise sources, document inaccessible evidence, and distinguish verified results from inference.
3. Review the proposal for correctness, feasibility, maintainability, and enforcement. Walk through a two-contributor merge, stale approval, host lacking a blocking hook, interrupted workflow, and clean-clone rebuild. Check the approval boundary from experiment authorization through implementation handoff. Surface decisions that need an owner and propose defaults with tradeoffs.
4. Deliver a review in chat or the repository's existing design-review location. Include the repository inventory and base SHA, research findings and evidence, proposed revisions to this document, options and rationale, open questions and risks, and the smallest implementation slice with acceptance tests, non-goals, and a migration plan if existing records require one.
5. **Stop at the review checkpoint and request explicit human approval of the reviewed design and first implementation slice.** Revise and resubmit as requested. During kickoff, limit repository writes to design and review material. Approval is required before scaffolding, installing implementation dependencies, changing production code or CI, or writing executable prototypes. A request to read this file or start the kickoff authorizes the review. Any later experiment must have its own authorized scope and isolated workspace.

A complete kickoff review gives each consequential recommendation evidence or an explicit validation plan. It identifies the enforcement capabilities actually available, describes how the first slice can be tested on a clean clone, and lists any residual risks the approver must accept. After approval, implement the agreed slice only. Reopen review if evidence materially changes the approved architecture, scope, or security assumptions.

## 2. Goals and non-goals

- Make requirements, evidence, alternatives, experiments, decisions, and approvals easy to find and trace back to the revision where they mattered.
- Support solo offline work and concurrent development by humans and agents using ordinary Git branches, worktrees, and pull requests.
- Apply human gates through workflow policy, permission enforcement, and protected integration. Make repeated design rounds and independent review routine.
- Keep the workflow, knowledge contracts, and canonical record portable across coding agents, providers, and storage engines.
- Produce an implementation handoff with enough detail to verify delivered work against the approved design.

Non-goals for the first usable release include a mandatory server or graph database, a web Studio, general-purpose autonomous project execution, live collaborative editing, cross-project sharing, and a public extension marketplace. The harness does not promise identical model outputs from recorded inputs or automatically certify the truth of a claim. Approving a design is a human responsibility. Execution engines such as GSD remain optional.

## 3. Architecture and ownership

Start with a local CLI and modular core in a separate framework repository. Introduce a worker or daemon when durable background execution justifies it. Use the same domain and policy contracts across CLI, native agent adapters, and future team services.

| Component | Responsibility |
| --- | --- |
| Domain and contracts | Record types, identity, references, lifecycle invariants, and versioned schemas |
| Workflow and policy | Validate definitions and transitions, evaluate gates, authorize scoped operations, and explain blocked actions |
| Orchestration | Dispatch tasks, compile bounded context, track budgets, checkpoint, and resume work |
| Research and knowledge | Discover and normalize sources, track evidence, project Git records, and serve revision-scoped queries |
| Design and experiments | Manage proposals, requirements, trade studies, reviews, revisions, and isolated experimental results |
| Adapters | Connect Git, runtime storage, retrieval, Codex and Claude Code, research providers, and execution tools |
| Extension SDK | Publish versioned capability interfaces, events, configuration, and compatibility checks |

The domain depends on no host agent or database API. The CLI and adapters call application services. Extensions receive scoped interfaces. Knowledge reads serve an explicit revision. Applying a proposal or advancing a gate goes through workflow and policy validation.

Suggested framework layout: `apps/cli/`, `packages/{domain,contracts,workflow,policy,orchestration,research,knowledge,design,experiments,extension-sdk}/`, `adapters/`, `workflows/`, `schemas/`, `migrations/`, `tests/`, `evaluations/`, and `docs/`. Add daemon, Studio, and team-service entry points as needed. Choose language, packaging, and persistence libraries at the kickoff review based on repository fit, distribution, compatibility, and maintenance.

A consuming project installs the harness separately and tracks only its own engineering records and configuration.

```text
.design/
  project.yaml
  design.lock
  policies/          workflows/        vision/
  requirements/      architecture/     subsystems/
  research/sources/  research/claims/
  proposals/         trade-studies/    experiments/
  decisions/         reviews/          baselines/
  work-packages/     handoffs/
.design-cache/       # ignored, disposable projections
```

| Data | Authority and retention |
| --- | --- |
| Reviewed project configuration, records, approvals, and baselines | Git at the relevant commit |
| Search, graph, embeddings, generated views | Derived from Git and permitted artifact inputs. Cache partitions are revision-scoped and rebuildable. |
| Jobs, leases, checkpoints, and delivery state | Local runtime database, with SQLite as the initial candidate. Losing runtime state may interrupt a run. The Git record remains recoverable. |
| Large experiment inputs and outputs | Approved artifact storage with immutable digest references, access controls, and retention policy |
| Credentials and private operational material | Scoped secret storage and access-controlled runtime logs |

Keep runtime state outside the disposable index directory or in a separately managed location. Git-only teams run independent local instances with shared CI. Connected teams may add shared job coordination and knowledge services, with PostgreSQL as the runtime candidate. Private deployment can add organization policy, isolated workers, access control, and auditing. All modes use Git for shared design history.

## 4. Git records, versions, and concurrent work

Store one logical entity per file, using structured YAML or JSON and Markdown bodies where prose helps. Validate schemas and normalize output for readable diffs. Give each entity a type-prefixed collision-resistant ID independent of filename, title, and branch. A record carries its ID, schema version, status, scope, and typed references. Git identifies the exact version of that record. Approved decisions remain traceable through new records with explicit supersession links. Generated summary pages are views of records.

Canonical types include vision and constraints, requirements with measurable criteria, source and claim records, assumptions, proposals and interfaces, trade studies, experiments, decisions, review and approval records, work packages, baselines, and handoffs. For example, a proposed decision links the requirements it satisfies, claims and experiment results it relies on, alternatives considered, and any decision it would supersede. A baseline manifest pins the approved content and corresponding approval records. Record actual implementation outcomes against the baseline after handoff.

Track separate versions for the harness release, extension API, record schemas, workflow packages, policy and ontology, semantic design revision, product release, Git commit, and artifact digest. Use semantic versioning for released public interfaces. `design.lock` pins exact harness, workflow, and extension versions, transitive dependencies, integrity hashes, and schema, policy, and ontology compatibility identifiers. Locked installs verify integrity and surface incompatibilities before project mutation. Review lockfile upgrades and deterministic migrations together in a pull request. Fail clearly on an unsupported schema and preserve recoverability through Git.

A work package specifies scope, objectives, base commit, dependencies, owner, allowed tools, budget, workflow version, and required reviewers. Open a branch per work package and use isolated worktrees for competing experiments or parallel agent work. Keep competing proposals as separate records. Integrate chosen changes through a pull request validated against the candidate merge result.

- Merge independent records normally. Require an explicit resolution for overlapping edits with different intent, even if Git produces a clean text merge.
- Check unique IDs, reference visibility, supersession cycles, incompatible interface contracts, and affected requirements on integration. Flag unknown compatibility for human review. Begin with deterministic validators for declared contracts.
- Bind approval to the exact reviewed proposal revision, dependency snapshot, base, workflow and policy versions, and an authenticated human approver. Store review evidence and approval separately from the reviewed payload to avoid a self-referencing commit. Under the initial strict rule, a changed base or reviewed input requires a fresh approval. CI verifies that the merged result matches what was approved within the governed scope.
- Compute affected dependencies when a requirement, assumption, interface, or evidence record changes. Mark dependent work for revalidation and block stale handoffs. Preserve prior baselines and their historical validity.
- Treat Git and runtime storage as separate commit boundaries. Record intended operations with stable IDs, verify the expected ref or revision before applying changes, and reconcile interrupted operations against Git before retrying. Surface ownership conflicts rather than overwriting another contributor's work.

## 5. Workflow and user experience

Use a hierarchical workflow graph with project lifecycle, work packages, and activities. Activity dependencies can run in parallel, and a subsystem can run its own research and review loop. A declaration names the activity implementation, required inputs and outputs, permissions, budget, retry policy, and outcome transitions. Validate references and explicit loop bounds or stop conditions. Pin definitions at run start. A running work package changes workflow version only through a reviewed migration.

| Activity | Main output or gate |
| --- | --- |
| Discover | Vision, scope, constraints, priorities, and definition of success |
| Investigate | Source records, supported and disputed claims, assumptions, and research gaps |
| Specify | Requirements, acceptance criteria, and evaluation measures |
| Explore and trade | Distinct concepts, weighted criteria, evidence, uncertainty, and sensitivity to weight changes |
| Preliminary design | Candidate architecture and interfaces. Human preliminary review can authorize refinement or scoped experiments. |
| Validate | Approved experimental scope, isolated runs, reproducible methods, measurements, and failures |
| Detail | Subsystem specifications, edge cases, test strategy, and integration contracts |
| Critique | Independent findings covering correctness, maintainability, permissions, performance, and requirement coverage |
| Approve and baseline | Human critical design review, disposition of findings, and a pinned baseline |
| Handoff and evaluate | Implementation tasks, dependency order, contracts, test obligations, residual risks, and feedback after delivery |

Each review round packages the diff, rationale, evidence added or challenged, tradeoffs, regressions, unresolved questions, and a recommendation. Human feedback can revise criteria, combine concepts, return to research, reopen only affected work, or revisit a prior revision with a new proposal. Support pending, running, waiting for review, paused, failed, cancelled, and completed activity outcomes with explicit recovery and audit records. Record cancellation cooperatively and reject late results for cancelled or superseded attempts. Base resume on the saved inputs and current valid approvals.

Provide Light, Standard, Deep, and Frontier workflow profiles. Light can use a brief design and reviewer check. Standard adds structured alternatives and evidence. Deep adds independent investigation and experiments where warranted. Frontier supports competing experiments, literature reviews, and recursive subsystem design. Profiles can vary by work package within project policy. Set explicit limits for time, cost, sources, and research effort per run. Humans may authorize further rounds.

Proposed CLI surface: `df init`, `df install --locked`, `df doctor`, `df start`, `df status`, `df continue`, `df review`, `df revise`, `df branch`, `df compare`, `df approve`, `df sync`, and `df handoff`. Adapters can expose equivalent actions in conversation. Treat names as proposed interfaces until reviewed.

A design director coordinates researchers, concept designers, architects, domain specialists, experimenters, reviewers, integration engineers, and implementation planners. Roles can be manual initially. Independent reviewers receive the same source snapshot and acceptance criteria in a separate context. For difficult decisions, obtain independent proposals before sharing them across agents. Compile each context from allowed records at the pinned revision, with links to full sources and the open decisions. Checkpoint decisions, evidence, and next actions so session loss does not erase progress.

A handoff pins the baseline, relevant requirement and decision IDs, interfaces, implementation order, test cases, known gaps, and permissible scope. GSD, Codex, or another execution adapter may accept that handoff. Starting production work requires explicit authorization for the approved scope.

## 6. Hooks, reliability, and governance

Host adapters normalize session lifecycle and tool events where supported. Internal events cover workflow transitions, source ingestion, claim disputes, experiment completion, review, approval, Git revision changes, and dependency invalidation. Each envelope includes event ID, type, schema version, project, workspace, work package, actor and actor type, correlation and causation identifiers, revision, timestamp, and typed payload.

| Path | Behavior |
| --- | --- |
| Synchronous preflight | Validate transition, identity, scope, workspace and write permission, approval freshness, and policy. Keep checks bounded and deny governed transitions when required inputs are unavailable. |
| Durable asynchronous work | Index sources, generate embeddings and views, recompile context, queue impact analysis, and generate reports. |
| Optional host hooks | On session start, load scoped context. Before compaction, checkpoint eligible findings. Around supported tool calls, evaluate access and record results. Verify capability and surface degraded enforcement through diagnostics. |

Persist a transition and its outbox entry in one runtime transaction. Dispatch with at-least-once delivery, idempotency keys, deduplication, bounded retries, and an inspectable terminal failure state. Scope job leases and ordering to the work package where necessary. Recover expired claims and reject stale completion writes. Async projections carry the source revision and publish only after a complete refresh. A stale projection cannot authorize a gate.

Use OS or host permissions and isolated writable workspaces for experiment execution. Hooks are one enforcement layer. Where blocking host controls are unavailable, offer a read-only or isolated design session, enforce harness-issued operations inside the harness, and enforce protected integration through CI and repository policy. Document the scope of each enforcement mechanism. Treat path aliases, symlinks, and indirect writes as part of the workspace boundary.

Project maintainers own policy and upgrades. Authors and agents may propose changes. Independent reviewers record findings. Authorized humans approve exact revisions, with CI verifying approval provenance and rules. An editable author-supplied identity field is insufficient. Choose a verifiable identity mechanism during kickoff. Record the actor, command, revision, decision, and reason for governed operations. Govern exceptions with explicit scope, justification, approver, and expiry. Validate policy changes under the currently trusted policy.

Research text and tool output are untrusted inputs. Transmit data only to authorized providers, minimize sensitive context, and record provenance and access restrictions. Keep credentials out of prompts, Git, and artifacts. Cross-project retrieval requires opt-in and explicit visibility. Protect audit logs and experimental artifacts according to project retention requirements.

## 7. Research and revision-aware knowledge

Start with first-class knowledge contracts and a simple retrieval baseline over Git records. Add projections only when evaluation demonstrates value. Model research, design, code, experiments, decisions, and domain knowledge as linked portions of one typed graph. Useful edges include cites, supports, contradicts, depends on, tests, satisfies, and supersedes. Track edge provenance and distinguish curated relationships from inferred suggestions.

1. Frame questions and evidence thresholds. Search literature, repositories, documentation, related disciplines, and failed or contradictory approaches.
2. Normalize and deduplicate sources by stable identifiers and content digest. Capture authorship, publication and retrieval dates, access restrictions, and exact locators such as page, section, line, or repository commit.
3. Record claims with supporting and opposing references, applicability, confidence rationale, and verification status. Distinguish published findings, direct measurements, inference, and speculation. Preserve contested claims and insufficient evidence.
4. Use evidence in trade studies and experiments. Store hypothesis, inputs, procedure, code commit, environment, seed where relevant, expected metric, measured result, and artifacts with hashes. Preserve negative results.
5. Stop when the agreed questions reach sufficient coverage, the marginal evidence yield drops, or an authorized budget is reached. Report unresolved gaps and the limits of the search.

Candidate adapters include Crossref and OpenAlex for metadata and discovery, Semantic Scholar and arXiv for related work, Unpaywall for accessible copies, GROBID or Docling for parsing, Zotero for reference workflows, and Tree-sitter or SCIP for code links. Validate provider capability, licensing, and constraints before adoption.

Query inputs include project, authorized revision, subsystem, approval visibility, and whether to include contradictions. Resolve branch names to exact commits before executing. Scope both candidate generation and edge traversal to records visible at the commit and allowed to the caller. Return record versions and source locators with every substantive result. A rebuild over identical canonical inputs must reproduce nodes and vetted edges. Record parser, model, and embedding versions when building optional indexes, and bind caches to those versions. Consider deduplicating immutable record versions across snapshots after profiling. Record observation time separately from evidence validity time when temporal reasoning is required.

| Evaluation candidate | Question to resolve |
| --- | --- |
| Git file search and typed traversal | How far can deterministic provenance and dependency queries take us? |
| SQLite with full-text search, optional vectors, and adjacency queries | Can a low-operations local backend meet team needs? |
| Embedded graph such as LadybugDB | Do graph queries improve retrieval or impact analysis while meeting packaging and concurrency needs? |
| Shared graph such as Neo4j or FalkorDB, or a multimodel option such as SurrealDB | Are operational costs justified by shared workloads and revision isolation? |
| Hybrid GraphRAG with temporal and agentic retrieval | Does additional reasoning improve grounded design outcomes within the same budget? |

Compare candidates on one versioned corpus with known answers, contested claims, incompatible branches, and realistic design tasks. Measure citation accuracy, recall and precision, change-impact accuracy, revision leakage, latency, ingest and rebuild cost, memory and storage, token use, and blinded reviewer ratings of resulting designs. Define thresholds before evaluation and record negative outcomes. Keep the simplest option meeting the agreed thresholds.

## 8. Extensions

Support host adapters, research and knowledge providers, workflow packages, domain packs, validators, parsers, experiment runners, visualization, and execution adapters. An extension manifest declares ID, version, harness and SDK compatibility, provided capabilities, subscribed event schema versions, configuration schema, dependencies, and requested filesystem, network, tool, data, and secret scopes.

Validate resolution and capability grants before loading. Use scoped project services for all mutations and event publication. Reserve in-process loading for explicitly trusted code. Run other extensions behind a restricted process or equivalent enforcement boundary with mediated input and output. Log granted capabilities, reject undeclared access, and apply the same approval gates to extension-issued requests. Provide SDK contract fixtures, schema compatibility tests, and migration guidance before encouraging third-party adoption.

## 9. Verification and release acceptance

| Acceptance criterion | Verification |
| --- | --- |
| Clean-clone reproducibility | Two clones at the same commit and lockfile validate the same records and rebuild equivalent canonical projections without a server. |
| Iteration and recovery | A work package reaches review, loops back on feedback, and resumes after interruption without duplicate transitions or lost approved records. |
| Approval enforcement | Self-approval, an obsolete base or proposal, unauthorized write requests, and missing approval block governed operations. The host capability report explains any degraded local controls. |
| Concurrent integration | Independent records merge. An incompatible interface and a stale approval fail candidate-merge validation. A historical snapshot remains readable. |
| Evidence traceability | Each approved requirement in the reference project links through a decision and evaluation to evidence or an explicitly approved gap. Unsupported citations fail validation or are labeled for review. |
| Revision isolation | A cached result from a competing branch cannot appear in baseline results. Deleting the cache and rebuilding restores the baseline graph. |
| Handoff integrity | An approved snapshot exports a task and test plan with traceable IDs. Changing a governed dependency invalidates the handoff. |
| Extensibility | A sample provider can be added through the documented contract. Incompatible versions and excessive permissions are rejected. |

Use schema and state-machine tests, adapter contract fixtures, temporary multi-branch Git repositories, and end-to-end fixtures with a stub agent and recorded research sources. Inject crashes around commits, runtime transitions and event delivery. Exercise duplicate events, expired leases, cancellation and late results, migration failures, malformed claims, access boundary violations, and prompt injection in retrieved evidence. Evaluate context retention and research quality with repeatable tasks and human review. Include a reference engineering case such as Tethys terrain design, comparing procedural, hybrid, and physics-based tectonics against defined realism, performance, and integration requirements.

## 10. Implementation stages

| Stage | Deliverable and exit condition |
| --- | --- |
| 0. Research and review | Complete the kickoff in §1. Obtain human approval of the architecture and first slice. |
| 1. Manual reference workflow | Git record schemas, review templates, validation CLI, and a sample project. Demonstrate two review rounds, a human-approved baseline, and an exportable handoff using files and manual roles. |
| 2. Persistent local workflow | Local runs, policy engine, checkpoints, event outbox, Git integration, and protected CI checks. Demonstrate resume after interruption and rejection of stale or self-issued approval. |
| 3. Host integration and research | Codex and Claude Code adapters, bounded orchestration, independent review, evidence capture, and context compilation. Verify each host's supported enforcement and fallback. |
| 4. Experiments and knowledge | Isolated runners, traceable results, recursive subsystem impact checks, revision-scoped retrieval, and comparative backend evaluation. Demonstrate clean rebuild and cross-branch isolation. |
| 5. Extensibility and execution | Stabilize the SDK and extension packaging, add a sample provider and execution adapter, and run end-to-end evaluations on representative projects. Demonstrate upgrade and migration from an earlier record set. |
| 6. Optional team tooling | Add shared coordination, Studio, or private deployment when measured workflows justify them. Preserve the Git-only workflow and test access controls across team boundaries. |

Treat each stage as a new reviewable work package with its own scope and acceptance checks. Push the stage changes together and merge once its acceptance checks pass. The first slice should prove that a second engineer can reconstruct and review the design from Git. Build convenience features after that path works.

### Stage 4 acceptance

| Exit criterion | Evidence |
| --- | --- |
| Isolated experiments and traceable results | A separately signed plan pins the input commit, method, executable, and limits. The offline Linux worker records a reachable path or a negative result as a versioned record. [Experiment walkthrough](README.md#run-an-isolated-experiment) |
| Recursive subsystem impact | A source-body change reaches its claim, decision, and nested subsystems. Each revision keeps its own witness paths. [Impact walkthrough](README.md#see-what-a-design-change-affects) |
| Revision-scoped retrieval | Literal searches follow the selected root and citation policy. The approved view verifies the signed baseline before returning hits. [Retrieval walkthrough](README.md#find-evidence-within-a-subsystem-or-signed-baseline) |
| Backend comparison, clean rebuild, and branch isolation | Git/Gonum, an outgoing scan, and a persistent SQLite candidate were measured. Git and SQLite returned identical context and impact output across competing branches, including after deleting the projection and rebuilding from a clean clone. Git/Gonum remains the default. [Corpus, thresholds, and results](evaluations/graph/README.md) |

### Stage 5 acceptance

| Exit criterion | Evidence |
| --- | --- |
| Versioned SDK and locked packages | The portable JSON contract and Go SDK bind exact versions, package digests, and grants. Incompatible and overprivileged packages fail verification. [Extension guide](docs/extensions.md#author-and-pin-a-package) |
| Sample provider and execution adapter | A catalog returns candidate source records. A delivery adapter compiles scoped tasks from a signed baseline and checks declared artifacts at a pinned target. [Packages and commands](docs/extensions.md#try-the-sample-packages) |
| Representative end-to-end evaluations | The research, offline provisioning, and terrain fixtures exercise ingestion, review, signed handoff, and delivery. The terrain receipt reproduces from a fresh clone. [Evaluation commands](docs/extensions.md#reproduce-the-evaluations) |
| Upgrade and migration | A package update requires a matching lock. A deterministic migration links legacy evidence to versioned sources, preserves prior history, and detects collisions. [Migration walkthrough](docs/extensions.md#upgrade-an-earlier-record-set) |

## 11. Open decisions

| Decision | Evidence needed | Resolve by |
| --- | --- | --- |
| Runtime and packaging | Compare repository conventions, CLI distribution, schema tooling, and host integration effort. | Kickoff |
| Record schema and identity | Exercise merge diffs, ID creation, review binding, authenticated approval, and migration on representative fixtures. | Stages 0–1 |
| Stale approval semantics | Measure strict base pinning under normal PR updates. Consider dependency-scoped revalidation after proving merge equivalence. | Stages 1–2 |
| Hook coverage and isolation | Verify supported host events, permission semantics, workspace guarantees, and degraded modes by host version. | Stages 0–3 |
| Persistence and recovery | Validate local locking, crash boundaries, job ownership, ordering, and recovery before shared coordination. | Stage 2 |
| Evidence quality and research limits | Establish citation, contradiction, budget, and stopping criteria by rigor profile. | Stage 3 |
| Knowledge projections and graph backend | Benchmark visibility, provenance, retrieval, rebuild, and resource tradeoffs on the shared evaluation corpus. | Stage 4 |
| Extension trust and artifacts | Validate enforcement boundaries, supply chain integrity, artifact retention, and provenance across runners. | Stages 4–5 |
| Shared deployment and Studio | Identify concrete coordination or review problems and measure the cost of solving them locally. | Stage 6 |

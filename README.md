# Design First

[![Git pins the candidate, the reviewer signs the manifest, and the CLI verifies the handoff](docs/review-flow.svg)](docs/walkthrough.html)

[Interactive walkthrough](docs/walkthrough.html) · Download the HTML and open it in a browser to explore the evidence graph and replay a stale approval.

Design First is a Git-backed design review CLI with local workflow checkpoints. Build with Go 1.26 and use Git 2.38 or later and OpenSSH with SSH signature support. The build uses a pinned pure-Go SQLite driver. Run `go mod download` before taking the build offline. Codex and Claude Code session hooks are available below.

```sh
go build -o /tmp/df ./cmd/df
go test ./...
```

## Install and update

On Linux or macOS, install Go 1.26 or newer, Git 2.38 or newer, and OpenSSH with SSH signature support. From a directory where you keep tool checkouts, run:

```sh
git clone https://github.com/MuiGoku123432/design-first.git
cd design-first
sh scripts/install.sh
"$HOME/.local/bin/design-first" version
```

The installer builds the checked-out revision, checks that the new executable starts, then replaces the installed binary in one rename. A build failure leaves the previous binary available. Put `$HOME/.local/bin` on your PATH or set `DESIGN_FIRST_BIN_DIR` to another install directory. The installed command is `design-first`. Use that name wherever the developer examples below say `df`. Your system disk-usage command keeps its name.

To update, run these commands in the same tool checkout:

```sh
git switch main
git pull --ff-only
sh scripts/install.sh
```

For a pinned install or rollback, check out the desired full commit with `git switch --detach COMMIT` and rerun the installer. The version output identifies the built commit and whether the checkout had local changes. Updating the binary leaves consuming repositories and workflow checkpoints in place. For offline builds, provision the Go toolchain and run `go mod download` while connected.

## Ingest an existing Git project

From the consuming project, select a committed revision and preview a patch. With no file arguments the command looks for top-level README, design, vision, and architecture documents and common Go, Rust, Node, and Python manifests. You can instead pass an explicit selection of repository-relative text files, including source code. For example:

```sh
design-first project ingest HEAD README.md docs/architecture.md > /tmp/project-ingest.patch
git apply --stat /tmp/project-ingest.patch
git apply --check --index /tmp/project-ingest.patch
git apply --index /tmp/project-ingest.patch
git diff --cached
git commit -m "Ingest project context"
design-first validate HEAD
design-first graph HEAD subsystem-project outgoing 1
design-first retrieve revision HEAD subsystem-project all architecture
```

Run `design-first project ingest HEAD` to use the defaults. Only files in that Git revision are eligible. Review the patch before committing because it copies the selected text into the shared design history. Ingest accepts up to 64 regular UTF-8 text files, at most 1 MiB each and 4 MiB total. Binary files, symlinks, directories, missing explicit paths, and files under `.design/` fail the preview.

The generated `subsystem-project` record links to one source per selected path and file version. Each source names the original commit and path, has a short searchable summary, and carries the full file in a linked body. Ingest records where information came from. Decisions, claims, and code dependencies require their own evidence and links.

To refresh, rerun ingest at the new revision with the full desired selection. Identical input produces an empty patch. Changing the selection updates the root’s outgoing links. Previously imported sources stay available for decisions that still cite them. Earlier Git revisions retain their original graph.

### Where memory lives

| Information | Storage and retrieval |
| --- | --- |
| Shared design history | Git stores the records and imported bodies. A clean clone can reconstruct the graph for a commit. |
| Graph traversal | Gonum builds a graph in memory from that revision. `graph` follows incoming or outgoing links, `retrieve` searches reachable IDs and summaries, and `impact` traces downstream records across revisions. The persistent SQLite graph remains an evaluated alternative. |
| Work in progress | Local SQLite storage keeps workflow checkpoints, panel submissions, and hook receipts. Linked worktrees share local state. Another clone can recover the committed design history and starts with its own local runtime state. |

## Plan and deliver in phases

Start with a committed vision. A planning agent proposes a roadmap with source quotations, phase dependencies, research questions, deliverables, and acceptance checks. Each phase can run its own research panel. A signed implementation handoff requires cited findings, a phase decision, and delivery evidence from prerequisite phases. [Vision-to-roadmap walkthrough](docs/roadmaps.md)

## Try the sample review

Copy the sample `examples/offline/.design` into a fixture Git repository. Commit the first review on the target branch and the revised proposal and second review on a proposal branch. Each UTF-8 JSON file describes one record with a version, ID, kind, text, and optional reference IDs, linked Markdown body, and interface contract fields. See the sample for the feedback and revision trail.

From the consuming repository:

```sh
df validate proposal
df review main proposal /trusted/design-policy.json > candidate.json
ssh-keygen -Y sign -f /path/to/reviewer-key -n design-first-review-v1 candidate.json
df handoff main proposal /trusted/design-policy.json candidate.json.sig
```

The policy is provisioned by the maintainer outside the candidate checkout. It sets `project`, `package`, `author`, `reviewer`, and `allowed_signers`. The last field names the OpenSSH allowed-signers file. Relative paths resolve from the directory containing the policy, so reviewers and CI can use the same policy bytes in different checkouts. Absolute paths are also supported. The reviewer compares the candidate and its manifest before signing. Keep the private key outside the agent workspace. Preserve the manifest, signature, reviewed refs, and trusted policy for historical verification. Verification recomputes the manifest, so changes to the target base, governed files or trust settings require a new signature.

`handoff` checks a candidate against the target you supply and exports its records to standard output. It does not publish refs or grant execution permission. Protected integration and authoritative target freshness require deployment separately.

For a baseline after integration, retain the candidate's signature and use a two-parent merge commit with the reviewed target as its first parent:

```sh
git merge --no-ff proposal
df baseline MERGE_COMMIT main /trusted/design-policy.json candidate.json.sig
```

The command checks that the integrated design matches the reviewed candidate, that the merge is in the target's first-parent history, and that the target still contains the approved design. Any change under `.design` requires reapproval for current export. For historical inspection, use the original merge commit as both the integration and target and supply the archived trust files. Pass an up-to-date target from your trusted source when you need a current result.

## Query the design graph

```sh
df graph proposal decision-offline outgoing
df graph proposal requirement-offline incoming 1
```

The first query follows the decision's references through proposals, reviews,
requirements, and evidence. The second lists records that reference the
requirement directly. Omit the depth to traverse all reachable records, or use
zero to inspect only the starting record. The result includes the resolved
commit, records, and directed edges. Version 1 records produce `references` edges. Research citations add
`supported_by` and `challenged_by` edges with passage locators.

The Gonum directed multigraph is rebuilt in memory from the selected Git snapshot. Branch
isolation and reproducible results come from resolving the revision before
reading any records.

The [graph evaluation](evaluations/graph/README.md) gives reproducible retrieval and impact results for competing Git branches, plus timings for Gonum, a simple scan, and Git snapshot loading.

## Use an extension

Run `df extension verify examples/extensions/design.lock` and `df extension provide examples/extensions/design.lock build-guides build` to try the offline source provider. A delivery adapter turns a signed design into tasks and checks, then compares a delivered Git revision with its declared artifacts. The [extension guide](docs/extensions.md) covers authoring packages, verifying a handoff, and upgrading legacy evidence.

## Find evidence within a subsystem or signed baseline

```sh
df retrieve revision proposal subsystem-deploy all "cache"
df retrieve revision HEAD decision-provision omit-challenges "offline"
df retrieve approved "$MERGE_SHA" main /trusted/policy.json candidate.json.sig decision-provision all "offline"
```

Run the command inside the project’s Git repository. The root can be a subsystem, decision, or other record. Retrieval follows outgoing links from that root, then finds case-insensitive literal matches in record IDs and summaries. A hit includes its exact commit and path, blob ID, summary, optional Markdown locator, and outgoing typed links. Results are ordered by record ID.

Use `all` to include supporting and challenging citations. With `omit-challenges`, the traversal skips challenging links before finding candidates. A source also reachable through a supporting link remains visible. The approved form uses the same signed merge, trusted reviewer, and target-freshness checks as `df baseline`. For historical review, pass the original merge commit as both merge and target.

## See what a design change affects

```sh
df impact main proposal
df impact main proposal source-build-guide
```

The first command compares two Git commits and traces incoming dependencies from every changed record. The optional record ID focuses on one change. Edits to a linked Markdown body, record moves, additions, and removals all count. An existing, unchanged record produces an empty report.

`changes` lists the old and new record paths and Git blob IDs. `base_affected` follows links that existed before the change, and `head_affected` follows links at the new commit. Each affected row names its nearest changed record and the number of hops. Follow `via[0].to` toward the change to reconstruct one shortest path. Parallel citations on that link retain their types and passage locators. Use the report’s commit and path with `git show COMMIT:PATH` to inspect the evidence.

Use version 1 records of kind `subsystem` to declare which decisions or other subsystems a component relies on. For example, a subsystem with `"refs": ["decision-provision"]` appears three hops from a changed `source-build-guide` in the research example, through `claim-offline` and `decision-provision`. Parent subsystems can reference that subsystem in turn. Use the report to select records for human review.

## Resume a local work package

Use a local target branch and proposal branch, or a remote-tracking branch refreshed from your trusted source. The package ID must match the trusted policy. Each command opens the local database, records one transition, and exits.

```sh
df workflow start offline main proposal
df workflow submit offline 1 /trusted/design-policy.json
df workflow feedback offline 2 "Add an offline acceptance test"
# Revise and commit the proposal, then submit the updated branch.
df workflow submit offline 3 /trusted/design-policy.json
df workflow status offline
df review main proposal /trusted/design-policy.json > candidate.json
ssh-keygen -Y sign -f /path/to/reviewer-key -n design-first-review-v1 candidate.json
df workflow finish offline 4 /trusted/design-policy.json candidate.json.sig
df workflow history offline
```

Use the version from the last checkpoint when submitting feedback or finishing. Retrying the same command at the same version returns its original receipt. Competing edits to that version produce a conflict. Finishing rechecks the submitted branch revisions, policy, candidate content, and reviewer signature. A completed checkpoint records the review outcome at those revisions. Use `handoff` or `baseline` for fresh verification before export.

Checkpoint history lives beneath `$XDG_STATE_HOME/design-first` (default `~/.local/state/design-first`) and is scoped to the clone's Git common directory. Linked worktrees share checkpoints. Separate clones have independent runs. Each committed row also serves as the ordered transition event, identified by work package and version.

## Verify a CI merge candidate

A consuming project's trusted CI job can verify a two-parent merge with:

```sh
df check-merge "$TARGET_SHA" "$PROPOSAL_SHA" "$MERGE_SHA" /trusted/design-policy.json candidate.json.sig
```

Provide all three commits from the integration host and fetch their history. Use a maintainer-controlled verifier, trust file, and allowed-signers file. The command checks both parents, recomputes the design content from Git, verifies the signature, and returns the checked revisions. A nonzero exit rejects the candidate. The repository administrator controls whether that job is required and whether merging requires an up-to-date target. The framework's own Go checks exercise the CLI on pushes, pull requests, and merge groups.

### Use the GitHub Actions verifier

The reusable workflow at `.github/workflows/design-review.yml` supports ordinary two-parent pull-request merges. In the consuming repository, enroll the assigned author and independent reviewer in `.design-review/policy.json` on the trusted target branch. Set `allowed_signers` to `allowed_signers` and place the reviewer's public allowed-signers entry beside the policy. Protect those files and the caller workflow under the existing maintainer policy.

Sign the candidate against that target, then commit the detached signature at `.design-review/approval.sig` on the proposal branch. This path sits outside the governed `.design` payload. The job reads trust from the base commit, the signature from the proposed merge, and the verifier from a pinned framework commit.

Add this caller to the consuming project's workflows, replacing `FRAMEWORK_COMMIT` with the full commit containing the reusable workflow:

```yaml
name: Design review
on: pull_request
permissions:
  contents: read
jobs:
  approval:
    uses: MuiGoku123432/design-first/.github/workflows/design-review.yml@FRAMEWORK_COMMIT
```

After exercising the job with a signed PR and a deliberately stale approval, require its check for up-to-date merges. The local workflow database and the reviewer's private key stay on their respective machines.

## Connect a coding agent to a review

Start a local work package first. In a trusted project's `.codex/hooks.json` (Codex) or `.claude/settings.json` (Claude Code), merge the following entry into the existing hook configuration. Replace the executable path with your installed binary and `offline` with the work package ID. The example assumes a shell-safe, fixed package argument.

```json
{
  "hooks": {
    "SessionStart": [
      {
        "hooks": [
          {"type": "command", "command": "/opt/design-first/bin/df hook session-start offline"}
        ]
      }
    ]
  }
}
```

Starting a session on the proposal branch loads its checkpoint number, state, and pinned Git revisions. The hook reports when the checkout or target has moved. It also recognizes a local branch tracking the proposal's remote branch. An unrelated checkout or missing work package produces empty output. The hook reads local checkpoint metadata and leaves review history untouched.

For a review session where the host should deny a particular tool, add a `PreToolUse` entry alongside `SessionStart`. This example denies calls that the host reports as `Bash`:

```json
"PreToolUse": [
  {
    "matcher": "^Bash$",
    "hooks": [
      {"type": "command", "command": "/opt/design-first/bin/df hook review-only", "onFailure": "block"}
    ]
  }
]
```

The denial applies only when the host invokes that matcher. File edits, other tool names, and existing shell sessions have their own host controls. Design approvals still use the signed CLI checks. Host configuration, event coverage, and command-hook failure behavior are documented in the [Codex hook reference](https://learn.chatgpt.com/docs/hooks) and the [Claude Code hook reference](https://code.claude.com/docs/en/hooks).

For hosts that emit `PreCompact`, add the entry below to the same `hooks` object. It records the current checkpoint and Git revisions for this session. The next `SessionStart` with the same session ID reports the saved checkpoint. Panel submissions are already durable when accepted.

```json
"PreCompact": [
  {"hooks": [{"type": "command", "command": "/opt/design-first/bin/df hook pre-compact offline"}]}
]
```

To preserve draft findings, append an absolute path to the `pre-compact` command in trusted settings. Stage a JSON object there with `session_id`, `revision` (the full checkout commit), and `findings` (an array of record IDs and text in the same format as panel submissions). Compaction checks the session, revision, and record IDs before saving the draft. An absent file means there is no staged draft. To retrieve the last saved draft, pass the same session’s `SessionStart` event to `df hook recover offline` on the proposal branch. Session startup injects only checkpoint metadata.

To record tool results, configure a `PostToolUse` command hook invoking `/opt/design-first/bin/df hook tool-result offline`. Claude Code can also send `PostToolUseFailure` to that command. It records the event name, tool and call IDs, checkpoint, commit, and SHA-256 of the reported result in the local workflow database. It discards the tool arguments and result text. The 64 KiB hook-input limit applies to the whole event. These receipts describe events delivered by the host and do not establish that every tool was observed.

Run `df doctor` to see the installed host versions and available fallback. Check your tool matchers against the names your host emits. [Isolated host check results](docs/host-conformance.md)

## Give independent reviewers the same context

```sh
df context proposal decision-offline 2 16384 > review-packet.json
```

This collects the decision and records reachable through two outgoing reference hops. The packet includes the resolved commit, directed edges, and a Git source locator for each record. Reviewers can inspect a cited file using `git show COMMIT:PATH` and open linked Markdown bodies at that same commit. Pass the packet as design material to each reviewer. If the complete packet exceeds 16,384 bytes, the command exits with the required size and writes no packet to standard output.

### Run a review panel

Copy the research example’s `.design` directory and `panel-plan.json` into a temporary Git repository. Commit the records, then start a panel and hand the two packets to reviewers in separate sessions.

```sh
df panel start provisioning-1 < panel-plan.json > receipt.json
df panel packet provisioning-1 builder > builder.json
df panel packet provisioning-1 maintainer > maintainer.json
```

Both reviewers get identical bytes, including any linked Markdown bodies for records in the packet, pinned to the commit printed in the receipt. Each returns a JSON result with that receipt’s `brief_sha256`, an outcome of `accept`, `request_changes`, or `insufficient_evidence`, and one or more findings. Each finding names a record in the packet. For example, a maintainer could submit the following after replacing the digest placeholder.

```json
{
  "brief_sha256": "<digest from receipt.json>",
  "outcome": "request_changes",
  "findings": [{"record": "claim-offline", "text": "State which dependencies must already be provisioned."}]
}
```

```sh
df panel submit provisioning-1 maintainer < maintainer-result.json
df panel submit provisioning-1 builder < builder-result.json
df panel report provisioning-1
```

The report lists pending reviewers and reveals findings once all reviewers submit or the deadline passes. An expired report preserves partial findings and names the missing reviewers. Rerunning a matching start or submission returns its receipt. To review a changed revision, start a new panel. Reviewer names assign work within a trusted local clone. Human approval still requires the signed manifest.

For an automated reviewer, use `df panel run provisioning-1 builder /absolute/path/to/trusted-adapter` in place of its manual submission. The executable receives the packet on stdin, writes one result to stdout, and gets `DF_BRIEF_SHA256`, `DF_REVIEWER`, and `PATH` in a temporary working directory. The panel reserves one automatic attempt per reviewer and limits elapsed time and result bytes. On Unix, deadline and output cancellation target the adapter’s process group. On other platforms the direct process receives cancellation. Use a foreground adapter and keep its children in that group. The report lists automatic attempts as `reserved`, `failed`, or `submitted`. A reservation left after a crash identifies work whose outcome is unknown. After an adapter failure, a reviewer can still submit manually before the deadline. The process runs with your OS permissions. Give hosted adapters their own sandbox and provider spending limit before authorizing paid work.

### Choose a research stopping rule

Put the research question, required evidence, and stopping rule in `criteria`. The CLI enforces the plan’s reviewer count, time, packet size, result size, and number of source records in the packet. Reviewers judge evidence quality. These starting profiles apply to one decision.

| Profile | Evidence required before recommending acceptance | Example panel limits |
| --- | --- | --- |
| Light | Cite a primary passage for the central claim. Record any known exception or missing evidence. | 2 reviewers, 3 sources, 15 minutes |
| Standard | Corroborate the central claim with an independent source or measurement. Seek a counterexample and record what was checked. | 2 reviewers, 8 sources, 45 minutes |
| Deep | Identify supporting and conflicting passages for each consequential claim. Record an independent check and explain unresolved contradictions. | 3 reviewers, 16 sources, 120 minutes |
| Frontier | Compare competing explanations and their evidence. Trace unresolved subsystem questions and record which independent experiment or literature search could distinguish the alternatives. | 4 reviewers, 24 sources, 240 minutes |

Stop when the criteria are met, further searching yields no new evidence, or the authorized budget is reached. Submit `insufficient_evidence` with the affected record and gap when the available evidence falls short. Source budgets count distinct records in the issued packet. They do not count external requests by a reviewer.

## Run an isolated experiment

The first experiment measures whether a decision reaches a target record within a chosen number of outgoing graph hops. It follows references and citations. Both supporting and challenging citations count as links. A positive result includes the shortest path found. A negative result records that the target was outside the specified reach. The measurement establishes connectivity, not whether a claim is true.

Start in a Git repository with the committed records from `examples/research/.design`. Use the same maintainer-provisioned policy and allowed-signers format as design review. On Linux, generate a plan with the installed `df` binary.

```sh
df experiment plan HEAD decision-provision source-build-guide 2 /trusted/policy.json > plan.json
```

The reviewer inspects the exact Git revision, decision, target, hop count, binary digest, graph-input digest, and 10-second worker limit in the plan. To authorize this scope, sign the plan with the assigned reviewer’s key outside the experiment workspace. Copy the detached signature back beside the plan.

```sh
ssh-keygen -Y sign -f /path/to/reviewer-key -n design-first-experiment-v1 plan.json
df experiment run plan.json /trusted/policy.json plan.json.sig > result.json
```

The runner verifies the signature and reconstructs the signed inputs before starting Bubblewrap. A change to the binary or trust policy requires a new signed plan. Replaying a plan uses its original commit even after a branch moves. Keep the plan, signature, policy, and allowed signers to verify the authorization later.

The fixed worker receives up to 1 MiB of record IDs and links on stdin and can traverse up to 32 hops. Its mount namespace includes the running binary, read-only system libraries, and an empty scratch directory. The checkout and home directory are outside that namespace. The worker starts with an empty environment and an isolated network namespace. Execution requires Linux, permitted user namespaces, and `/usr/bin/bwrap` with `--ro-bind-fd` and `--disable-userns` support (tested with 0.12.0). Setup errors and timeouts fail the command before it emits a result.

A successful run writes one version 2 experiment record to stdout, including the signed-plan digest, time, platform, and measurement. For the sample, the path is `decision-provision → claim-offline → source-build-guide`. To retain either outcome in Git, copy the result into `.design` under a unique filename and commit it on the evidence branch. Run `df validate HEAD`, then `df graph HEAD decision-provision incoming 1` to see the experiment linked to the decision. Earlier commits retain their original graph. A signature authorizes the procedure. The normal design review still governs acceptance of the result.

## Record research evidence

Copy `examples/research/.design` into a sample repository and commit it. The example links a decision to a claim and cites two passages in the same document, one supporting the claim and one qualifying it.

```sh
df validate HEAD
df graph HEAD source-build-guide incoming 1
df context HEAD decision-provision 2 16384
```

Use version 2 for `source` and `claim` records. A source records a stable identifier and retrieval date. A claim records its basis (`reported`, `measured`, `inferred`, or `speculative`), a rationale, and citations with source IDs and exact passage locators. Document missing evidence in `gap`. Each claim must include a citation or an explicit gap. Reviewers assess the source text and the strength of the claim. The validator checks that citations resolve within the selected Git revision and that each declares its relationship and locator. Existing version 1 records can link to claims or sources through `refs`.

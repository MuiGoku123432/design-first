# Design First

Design First is a Git-backed design review CLI with local workflow checkpoints. Build with Go 1.26 and use Git 2.38 or later and OpenSSH with SSH signature support. The build uses a pinned pure-Go SQLite driver. Run `go mod download` before taking the build offline. Host hooks are planned for Stage 3.

```sh
go build -o /tmp/df ./cmd/df
go test ./...
```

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
commit, records, and directed edges. Edges currently carry the
`references` type from the version 1 record format.

The Go index is rebuilt in memory from the selected Git snapshot. Branch
isolation and reproducible results come from resolving the revision before
reading any records.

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

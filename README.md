# Design First

Stage 1 is a manual Git-backed review tool. Build with Go 1.26 and use Git 2.38 or later and OpenSSH with SSH signature support. There are no Go module dependencies. Host hooks are planned for Stage 3.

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

The policy is provisioned by the maintainer outside the candidate checkout. It sets `project`, `package`, `author`, `reviewer`, and `allowed_signers`. The last field is an absolute path to the OpenSSH allowed-signers file. The reviewer compares the candidate and its manifest before signing. Keep the private key outside the agent workspace. Preserve the manifest, signature, reviewed refs, and trusted policy for historical verification. Verification recomputes the manifest, so changes to the target base, governed files or trust settings require a new signature.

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

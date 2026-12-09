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

# Git integration and reviewer identity

## Candidate merge and recovery

### Takeaway

Use system Git 2.38 or later for local candidate-tree preflight. At a hosted integration boundary, evaluate the candidate actually selected by the host.

### Cited findings

- Git 2.38 documents `git merge-tree --write-tree`, which writes a tree object without touching the index or working tree. Check the exit status since conflicts can also produce a tree. [Git 2.38 merge-tree](https://git-scm.com/docs/git-merge-tree/2.38.0.html)
- Linked worktrees share most refs and repository configuration. They provide checkout separation. [Git worktree refs and configuration](https://git-scm.com/docs/git-worktree#_refs)
- `git update-ref` can compare-and-swap against an expected old object ID. Concurrent readers can see a subset of a multi-ref update. [Git update-ref](https://git-scm.com/docs/git-update-ref#_description)
- Local pre-commit hooks can be bypassed. [Git hooks](https://git-scm.com/docs/githooks#_pre_commit)

### Inferences

- A linked worktree is suitable for cooperative drafting. For untrusted experiments, use a distinct clone or exported input tree inside a separately enforced OS or host sandbox. Preserve only authorized output.
- Avoid updating the user's checked-out ref from a retrying background worker. In a later stage, persist a stable operation ID and intent, verify the expected ref, publish to one authoritative ref, and reconcile from Git after process loss. If the target ref moved to unrelated content, stop for resolution.
- Prove independent record merges and a clean text merge that still violates a declared interface invariant. Under strict base pinning, both original approvals can be valid at the starting tip, but merging the first makes the second require renewed review even if its records are independent.

### Gaps

- Hosted merge method, branch protection, Git version matrix and base SHA were unavailable from the supplied workspace. Accept only documented platform support until test fixtures run after approval.

## Protected integration and authenticated approval

### Takeaway

Use detached offline approvals over an exact review manifest and a maintainer-controlled trust root. For a hosted protected branch, require fresh candidate validation and retain platform review as a separate control.

### Cited findings

- OpenSSH documents detached signing and verification, namespaces, and the allowed-signers file. [OpenSSH ssh-keygen](https://man.openbsd.org/ssh-keygen#ALLOWED_SIGNERS)
- GitHub review objects expose account identity, state, timestamp, and reviewed commit ID. [GitHub pull request reviews REST API](https://docs.github.com/en/rest/pulls/reviews#list-reviews-for-a-pull-request)
- GitHub protected branches support stale review dismissal for a changed diff/merge base, strict up-to-date required checks, limiting the check to an expected app, and closing admin bypasses. [GitHub protected branches](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches)
- Merge queues test the newest target plus preceding queued PRs. GitHub Actions checks need the separate merge_group trigger. Queue availability depends on organization ownership and plan. [GitHub merge queue](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/configuring-pull-request-merges/managing-a-merge-queue)
- GitHub cautions against checking out or running untrusted PR content in privileged Actions workflows. [GitHub secure use](https://docs.github.com/en/actions/reference/security/secure-use)

### Inferences

- Sign a deterministic manifest containing project ID, approval purpose, exact integration base, approved payload digest, transitive governed dependencies, policy and workflow identifiers, and signer principal. Track detached approval independently of its signed payload. Validate the candidate's governed content against the manifest and consult the trusted prior policy for allowed signers. Reject mismatched project or purpose, old base, changed content or policy, untrusted signer, and disallowed self-approval. The signature proves key possession. Maintainer enrollment and custody outside agent access supply the operational human-identity guarantee.
- Trust the configured reviewer/author roles and authenticated contributor identity where collaboration enforcement is claimed. A candidate-supplied Git author string cannot establish author identity. Keep signer revocation policy and the protected gate outside candidate control.
- Initially serialize integration. On GitHub, use strict up-to-date checks, disable bypass as configured, pin required-check provenance and verify candidate content with a trusted validator. Treat candidate records as data. Evaluate queues later because predecessor changes invalidate exact-base approvals and the candidate may differ from the PR head.
- Review the first approval as two layers. Signature verification proves the historical approval against the reviewed objects and policy, while a distinct gate evaluates whether those objects and permissions still authorize a current handoff. Opening a design approval never grants execution credentials.
- Local validation in a clone is a portable gate for harness actions. Without trusted branch configuration it cannot prevent a user or agent from invoking Git directly.

### Gaps

- No organization settings or protected integration were verified. After approval, test platform eligibility, reviewer dismissal, candidate SHA selection and required-check trust with a disposable repository if deployed.
- OpenSSH tool packaging and the minimum supported distribution version need a clean-clone capability test. Approval key rotation and historical verification policy need a maintainer decision.

### Comparison of approval gates

| Gate | What it binds | Operating tradeoff |
| --- | --- | --- |
| Target-base trust plus detached SSH signature | Exact manifest bytes, reviewer principal, and project namespace. Compare the manifest with the governed path/blob set and dependency closure in the integration candidate. The validator loads authorization policy and keys from the actual trusted target tip or an external pin. | Portable and offline-verifiable. Maintainers own initial enrollment, revocation, key custody, and a trusted verifier. A random clone cannot bootstrap trust merely by shipping an allowed-signers file. |
| GitHub PR approval plus protected check | An authenticated platform account and review state associated with a PR commit. An external verifier must independently bind the approved manifest digest, exact current target tip, and actual candidate. A PR review body can carry the digest, but it is still platform evidence requiring an authorized live lookup and dismissal handling. | Easier reviewer UX and organization identity management. A plain approval does not bind the base or scope, and offline verification requires an independently signed attestation or a separate detached approval. |
| Both | Detached signature establishes portable approval. Protected PR review and trusted required checks independently enforce platform integration. | Strong practical hosted option with two gates and extra review friction. Stage 1 can simulate protected integration without selecting a hosting plan. |

Identity for the no-self-approval rule must come from a trusted work-package owner assignment, an enrolled proposer signing the submitted scope, or authenticated host provenance mapped to project principals. Git author and committer strings are configurable metadata. Track the submitter, relevant mutators or co-authors covered by the rule, designated owner, and reviewer distinctly. A trusted assignment or authenticated submission identifies an accountable principal, while it cannot prove who wrote every line. A single-person installation must explicitly surface an independence exception or lack of independent approval. [Git commit metadata](https://git-scm.com/docs/git-commit#_commit_information)

For Stage 1, choose one local candidate merge strategy and a single target tip. Model reviewed content as a deterministic path/mode/blob manifest for all governed files, including a versioned dependency closure, with a narrowly defined exception for the separately validated approval envelope. Check the candidate's governed tree against it. Keep the approved input objects or content reachable from the baseline. GitHub merge commits, squash commits, and rebase commits have different IDs and preserve different history. In particular, GitHub rebases rewrite SHAs. For the first hosted gate, select one supported merge method and verify the platform-created candidate for the same base, head and method. Test any additional method for governed-tree equivalence independently, including preservation of archived approval inputs, before enabling it. Do not use a PR head SHA or assume the eventual integration commit SHA is equal to a synthetic check commit. [GitHub merge methods](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/configuring-pull-request-merges/about-merge-methods-on-github), [GitHub Actions PR and merge-group events](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#pull_request)

A trust-root update is itself a governed change. Verify with the currently protected target policy, then apply the successor after authorized integration. For offline clean clones, provision the initial trusted commit or signer fingerprint out of band. Verify historical records under their authorized historical trust policy while applying current revocation/eligibility semantics to new actions.

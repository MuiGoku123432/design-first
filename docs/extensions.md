# Extension SDK v1

A project can add an offline source catalog or a delivery adapter by reviewing a JSON package and its lock entry. The Go SDK exports the same package types at `github.com/MuiGoku123432/design-first/sdk`. Pin the Go module by commit when building against this version. Other languages can produce the JSON directly.

## Try the sample packages

Build `df` and set `LOCK` to the absolute path of [the sample lock](../examples/extensions/design.lock). From a consuming repository with a signed design baseline, run the handoff and assessment commands against its target branch.

```sh
df extension verify "$LOCK"
df extension provide "$LOCK" build-guides "build"
df extension handoff "$LOCK" work-plan "$MERGE_SHA" main "$TRUST" "$SIGNATURE" decision-offline
df extension assess "$LOCK" work-plan "$MERGE_SHA" main "$TRUST" "$SIGNATURE" decision-offline
```

The provider returns the verified package pin and matching v2 source records, sorted by ID. Queries are case-insensitive literal matches on ID, summary, or source identifier. Review a source before adding it to the project. The CLI emits candidates on stdout.

The handoff verifies the signed merge, checks the target for governed changes, and walks only records reachable from the selected root. The output contains the approved package and project identity, the merge and target commits, decisions as tasks, requirements as checks, typed dependencies, and Git locators. A scope must contain at least one decision. A consumer can follow the locators to read the complete records. Starting implementation remains a separate human decision.

Assessment reads regular-file blob IDs from the same pinned target. Each scoped requirement gets a result for every declared check, or an `uncovered` result. The overall status is `passed` only when at least one requirement is present and every scoped check passes. Missing files, symlinks, unexpected contents, and uncovered requirements yield `incomplete`. Both statuses are valid receipts and exit successfully. A consumer enforcing acceptance must inspect the JSON status. Signature or package errors exit unsuccessfully. The fixture’s expected file contains the UTF-8 bytes of `offline provisioning verified` followed by a newline. A match establishes byte identity with that fixture. It does not measure offline behavior by itself.

## Author and pin a package

1. Pick a lowercase ID starting with a letter. Use letters, digits, or hyphens and at most 80 characters. Save the package as `ID.json` beside `design.lock`, outside the governed `.design/` records directory.
2. Declare the ID, release version, harness and SDK versions, capability, and scopes. The harness extension contract and the SDK must both equal `1.0.0`. Package versions use three numeric components. Each package is self-contained. V1 accepts built-in capability names and fixed configuration fields. Arbitrary code, dependency loaders, event subscriptions, shell commands, and network or credential access have no operations in this format.
3. Calculate SHA-256 over the exact package file bytes. Add its ID, release version, digest, and grants to a format-1 lock. Treat the lock as trusted project configuration and review lock changes together with package changes. The command resolves packages beneath the lock directory and verifies every entry before dispatch. Results identify the grant and digest used.
4. Run `df extension verify path/to/design.lock`. Change the version and digest together when releasing an update. Keep prior packages and locks in Git to replay prior behavior.

| Capability | Configuration | Required scopes in order |
| --- | --- | --- |
| `research.catalog` | A nonempty `catalog` array of sources with a unique `source-…` ID, text, identifier and retrieval date in YYYY-MM-DD format | `catalog.read` |
| `execution.handoff` | Accept a pinned design and compile scoped tasks and checks | `handoff.read` |
| `execution.handoff` with delivery checks | Each entry in `checks` names a requirement ID, a literal repository-relative path, and the expected Git blob object ID. Use the delivery repository’s object format. | `handoff.read`, `delivery.blob-id` |

The [catalog](../examples/extensions/build-guides.json) and [execution adapter](../examples/extensions/work-plan.json) are complete packages. The [terrain evaluation](../cmd/df/terrain_evaluation_test.go) constructs independent packages using Go, upgrades the catalog, signs the resulting design, and consumes the handoff with a stub implementation agent.

## Upgrade an earlier record set

From a clean branch at the legacy revision, preview the patch. Each v1 evidence record keeps its ID and inbound references and gains a link to a v2 source. The source cites the original evidence file at the exact Git commit. Its retrieval date is the commit’s UTC date, used as an archival observation date. The conversion adds no claims about external sources.

```sh
df migrate evidence HEAD > /tmp/evidence-upgrade.patch
git apply --stat /tmp/evidence-upgrade.patch
git apply --check --index /tmp/evidence-upgrade.patch
git apply --index /tmp/evidence-upgrade.patch
git diff --cached
```

Commit the reviewed upgrade on the branch, run `df validate HEAD`, and submit it for fresh design approval. The old commit stays readable. A second preview on the upgraded commit is empty. A collision with an unrelated source fails the whole preview. A project without legacy evidence produces an empty patch.

## Reproduce the evaluations

```sh
go test ./cmd/df -count=1 -run 'Test(ExtensionLockRejectsInvalidPackages|CatalogToResearchProject|ApprovalFromFreshClone|MigrateLegacyEvidence|TerrainExtensionLifecycle)$'
```

| Evaluation | Expected outcome |
| --- | --- |
| Research project | Import the provider’s build guide into a project, validate the records, and retrieve the cited source from its decision. |
| Offline provisioning | Export a signed task plan. Observe missing, mismatched, and matching delivery bytes. Reject unsigned and stale handoffs. |
| Terrain reference tile | Reject an unpinned provider update, accept the reviewed update, deliver a reference grid from a signed plan, and reproduce the same receipt from a fresh clone. |
| Legacy records | Generate a deterministic patch without dirtying the checkout. Apply it through Git, verify the old history and new references, rerun with no changes, and reject a conflicting destination. |

The terrain fixture tests extension integration and reproducibility. Terrain realism and implementation-agent quality were outside this evaluation.

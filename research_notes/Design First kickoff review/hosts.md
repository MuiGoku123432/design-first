# Host hooks and permissions

## Which hooks can supplement the first slice?

### Takeaway

Both hosts document pre-execution denial on covered tools and lifecycle hooks for context and checkpointing. The project can keep host integration optional in the first slice.

### Cited findings

- Codex 0.175.0 is the current stable publisher release at the December 9 review. 0.173.0 introduced `onFailure: "block"` for supported synchronous command and MCP tool hooks. The live hooks reference does not specify that field, so verify on the pinned host and surface before requiring it. [Codex 0.175.0](https://github.com/openai/codex/releases/tag/rust-v0.175.0) · [Codex 0.173.0](https://github.com/openai/codex/releases/tag/rust-v0.173.0)
- Current Codex reference covers shell and unified exec, apply_patch, MCP, and most local functions in PreToolUse/PostToolUse. Hosted tools and specialized opt-outs sit outside that coverage. Input sent to an existing unified exec session via write_stdin does not trigger another PreToolUse. PostToolUse cannot undo effects. SessionStart and PreCompact are documented, and transcript format is unstable. An older OpenAI migration reference describing shell-only coverage conflicts with the current hook reference and should not be used as a universal feature matrix. [Current tool coverage](https://learn.chatgpt.com/docs/hooks#tool-coverage) · [PreCompact](https://learn.chatgpt.com/docs/hooks#precompact) · [Older migration reference](https://github.com/openai/skills/blob/main/skills/.curated/migrate-to-codex/references/differences.md)
- Claude Code's publisher marks 2.1.340 latest. Claude Code documents PreToolUse denial and synchronous `onFailure: "block"` for command and HTTP hooks since 2.1.295 and MCP tool hooks since 2.1.328. Many events default to proceeding when a hook fails. Deny behavior depends on event and mode, and installed mods can complicate enforcement outside managed guard configurations. [Claude Code 2.1.340](https://github.com/anthropics/claude-code/releases/tag/v2.1.340) · [Block on hook failure](https://code.claude.com/docs/en/hooks#block-the-action-when-a-hook-fails) · [Permission precedence with hooks and mods](https://code.claude.com/docs/en/permissions#precedence-among-rules-hooks-and-mods)

### Inferences

- The portable boundary is the harness validator on harness operations and trusted integration controls on protected refs. Host hooks supplement these controls for mapped tools. Host approval concerns a specific tool action and provides no evidence that someone approved a Design First baseline.
- A later `doctor` capability report should distinguish documented support, verified behavior on a particular release/platform/configuration, and unavailable or disabled paths. Missing verified enforcement selects review-only mode or a separately isolated runner, without claiming worktree-only containment.

### Gaps

- The coordinator observed Codex CLI 0.175.0 and Claude Code 2.1.337 using version commands. No live hook conformance or fault injection was attempted in kickoff. Require approval of an isolated validation scope before checking matched and unmatched shell, edit, and MCP calls, missing and malformed hooks, timeouts, disabled/untrusted settings, and session lifecycle events on each intended surface.

## Which permission boundary governs execution?

### Takeaway

The execution environment must enforce filesystem, network, and credential scope independently of workflow instructions and repository-controlled host settings.

### Cited findings

- Codex documents read-only and workspace-write modes separately from approval policy. The latter may include temporary directories and protects metadata paths such as .git by default. Command network policy and hosted tool/app/MCP capabilities require separate controls. [Codex approvals and security](https://learn.chatgpt.com/docs/agent-approvals-security#protected-paths-in-writable-roots)
- Claude Code's OS sandbox applies to shell commands and descendants. Built-in file/web tools use permission rules, while local MCP servers, command hooks, and helpers run outside the Bash sandbox. Exclusions and unsandboxed retries can widen shell access. Managed settings can restrict widening. Whole-process containment requires an outer boundary where built-in coverage is insufficient. [Claude Code sandbox coverage](https://code.claude.com/docs/en/sandboxing#what-runs-outside-the-sandbox) · [Managed sandbox](https://code.claude.com/docs/en/sandboxing#configure-the-sandbox-for-your-organization)

### Inferences

- Run later experiment jobs with explicit bounded grants tied to a specific snapshot and isolated workspace, separate from the baseline approval. Keep integrations and remote credentials outside the runner unless granted explicitly. Preserve audit evidence without secrets. A worktree is a Git concurrency mechanism and may share Git storage with its parent.

### Gaps

- Platform and host configuration are deployment decisions. Validate aliases/symlinks, writes through child processes, writable temp directories, access to shared Git storage, unsandboxed retries, and network/credential boundaries in the later authorized isolated tests.

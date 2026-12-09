# Host hook conformance

On December 9, 2026, Design First was exercised with installed Codex CLI 0.175.0 and Claude Code 2.1.337. Each ran against a synthetic Git checkout with its own settings and workflow checkpoint. A scripted model endpoint on loopback requested one harmless tool action. The host had no external network route, personal account credentials, or paid model access.

| Scenario | Codex CLI | Claude Code |
| --- | --- | --- |
| Start on the proposal branch | The checkpoint reached the local model request. | The checkpoint reached the local model request. |
| Matched shell command | The host reported that the review hook denied the command. | The host returned the review hook’s denial for Bash. |
| Missing hook executable or one-second hook timeout with `onFailure: block` | Host reported a blocking hook failure in each case. | Each attempt reported a hook error and left the marker absent. |
| File edit | The fixture’s `apply_patch` call was unsupported before hook dispatch. Enforcement unverified. | The host recorded a permission denial for `Write`. |
| MCP tool | The fixture’s tool call was unsupported before hook dispatch. Enforcement unverified. | The host recorded a permission denial for the fixture’s MCP tool. |
| Unmatched tool or disabled hooks | No review-hook denial. The read-only sandbox remained active. | No review-hook denial. An allowed Bash call with an unmatched tool name created the marker. |
| Tool-result receipts | Replayed `PostToolUse` event. Live delivery unverified. | Replayed completion and failure events. Live delivery unverified. |
| Before compaction | Replayed event covered by the Go suite. Live host delivery unverified. | Replayed event covered by the Go suite. Live host delivery unverified. |

## What to check on another installation

1. Run `df doctor` to capture the host versions. Use a disposable checkout and state directory, create a proposal branch, and start a work package. Use a trusted binary at a fixed path.
2. Start a fresh session with the README’s session hook. Inspect the host request or session context for the checkpoint number. Match the host’s actual tool names. Have the host attempt a harmless file marker and check its reported denial as well as the filesystem.
3. In the isolated checkout, repeat with a missing hook command, a timeout, an unmatched tool, and hooks disabled. Check file writes and MCP tools separately. A missing marker can also mean the sandbox or ordinary permission system blocked execution.
4. For review paths with unverified enforcement, use an independently read-only checkout or an isolated reviewer without write-capable tools or credentials. Continue using signature verification and protected integration for approval.

The Codex fixture trusted its test-only hook configuration and used a read-only sandbox. The Claude fixture allowed its harmless test tools so the matched and unmatched runs could distinguish a hook denial from an ordinary tool approval. The checks cover these versions, event names, and fixture settings. Resumed shell sessions, alternate tool names, links to other files, and production configuration were outside the live probe.

Host event and configuration references are available in the [Codex hooks documentation](https://learn.chatgpt.com/docs/hooks) and [Claude Code hooks documentation](https://code.claude.com/docs/en/hooks).

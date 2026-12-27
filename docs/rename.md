# Move an existing checkout to BoxMyAgent

The new client uses its own configuration directory and credential-store entries. Before replacing an installation, record outstanding run and command IDs, save any reports you need, and preserve the old service data, master key and client state. Use the old client to reconcile any pending submissions. A fresh client has no local record of the previous `resume-run --last`.

## Update the client

Build from a source checkout with `make cli` or follow the [installation guide](install.md). Update scripts, CI configuration and MCP client registrations together.

| Previous name | Current name |
| --- | --- |
| `agentsbx`, `agentsbxd`, `agentsbx-mcp` | `boxmyagent`, `boxmyagentd`, `boxmyagent-mcp` |
| `AGENTSBX_URL`, `AGENTSBX_API_KEY` | `BOXMYAGENT_URL`, `BOXMYAGENT_API_KEY` |
| `AGENTSBX_SESSION_ID` for scoped MCP access | `BOXMYAGENT_SESSION_ID` |
| `agentsbx.toml`, `.agentsbxignore` | `boxmyagent.toml`, `.boxmyagentignore` |
| Python imports `agentsbx`, `agentsbx_rl` | `boxmyagent`, `boxmyagent_rl` |
| TypeScript module `sdk/typescript/agentsbx.ts` | `sdk/typescript/boxmyagent.ts` |

Use `boxmyagent login --url "$BOXMYAGENT_URL"` from a terminal or supply the current API key through a secret manager. Use HTTPS outside loopback. The CLI refuses to forward either generation of control variables through `--env`. See the [SDK guide](../sdk/README.md) for session grants and examples.

The client looks for `profile.toml` under `boxmyagent` in the OS user configuration directory. On Linux this is normally `~/.config/boxmyagent`. On macOS it is `~/Library/Application Support/boxmyagent`. Review the old profile before moving settings. Only the new profiles and explicit flags configure commands, network access, environment forwarding and deletion.

## Check file selection before the first upload

The CLI combines `.gitignore`, `.agentsbxignore` and `.boxmyagentignore` rules in each visited directory. Exclusions are additive. A line beginning with `!` cannot bring an excluded path back into scope. The scanner also retains `sync.exclude` entries from the previous checkout and user profiles. It skips retired `agentsbx.toml` files during automatic sync. Keep raw secrets out of configuration and ignore files.

The CLI and workspace file API reserve both `.agentsbx` and `.boxmyagent` directories and both generations of temporary staging names. Point the client at the project root. Choosing the inside of a private directory as the source is refused.

Run these checks from the project checkout. The first two are local. The last one checks the configured service.

```sh
boxmyagent config show --effective
boxmyagent --json sync-plan
boxmyagent doctor
```

Confirm that private files appear in the exclusions, then move the rules you still need into the new files. Recheck before retiring legacy rules. If a legacy profile cannot be read or its exclusions cannot be parsed, resolve that error before syncing.

## Preserve historical results

HTTP paths remain under `/v1`. Keep existing resource IDs and request keys unchanged. The manifest hash still starts with the exact domain bytes `agentsbx/manifest/v1\x00` ending in one NUL byte. Old checkpoints and new clients therefore agree on the same eligible file tree. Changes to the selected files can still change the digest.

For a fresh [service installation](self-host.md), use a separate private data directory. Verify any restore on an isolated host before switching clients. Never run two controllers against the same writable service data or retry an uncertain command solely because a client name changed.

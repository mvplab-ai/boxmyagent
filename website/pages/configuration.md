# Configure a checkout and define jobs

Use `boxmyagent.toml` to give collaborators the same test command and report paths. Keep service credentials and operator decisions outside the repository. This guide uses a fresh copy of the [cart example](quickstart.md) so you can inspect the effective settings before running anything.

## Start with a named job

From the source repository root, make a temporary copy. The file you create below belongs in that copy alongside `run_tests.py`.

```sh
umask 077
job_example=$(mktemp -d)
cp -R examples/first-run "$job_example/cart"
cd "$job_example/cart"
```

Save the following as `boxmyagent.toml`.

```toml
version = 1
network = "none"
timeout_s = 30

[sync]
exclude = ["reports", "scratch"]
exact = false
delete = false

[jobs.cart]
argv = ["python3", "-B", "run_tests.py"]
collect = ["reports/tests.xml"]
```

Each entry in `argv` becomes one argument. Quoted spaces inside a string stay in that argument. Pipes, redirection, globs and environment substitutions have no special meaning in an argument vector. Prefer a checked-in program when a task needs several steps.

The exclusion for `reports` keeps reports on the client out of future uploads. It does not prevent the guest from creating `reports/tests.xml` or the controller from collecting a fresh result. This distinction matters when a checkout contains an old passing report.

## Check the effective values

These checks run on the client. You can use them while offline.

```sh
boxmyagent --json config show --effective
boxmyagent --json sync-plan
```

Look for `effective.jobs.cart.argv`, the 30-second timeout and `network=none`. The `sources` object helps explain settings that differ from the checkout. You may see absolute local paths. Remove them before sharing a config dump. The sync plan describes the files selected for transfer. Check the largest files, exclusions, file count and byte count.

When the client is connected to a disposable project with a Python guest, run the named job.

```sh
boxmyagent job run cart
```

Expect a nonzero exit for the original cart. Keep the printed run ID, then inspect the report with `boxmyagent artifacts run_ID`. A job name selects the local recipe. Each new invocation creates new work. Use the saved run ID to recover a previously accepted invocation.

## Understand precedence

| Source | When read | How to use it |
| --- | --- | --- |
| Built-in defaults | At the start of configuration | Version 1, no network, 60-second command timeout, server-selected image |
| `boxmyagent.toml` | At the selected checkout root | Shared jobs, exclusions and conservative defaults |
| `profile.toml` | Under the operating system user configuration directory for `boxmyagent` | User-controlled defaults and approvals. The profile can override checkout settings |
| Command flags | When explicitly supplied to a supported subcommand | Set run-specific values such as `--timeout 20` or `--network none` |

The CLI loads settings from the working directory selected by `--source` when that command supports it. It does not walk up to a parent repository to look for another job definition. You can inspect a checkout from outside it with `boxmyagent config show --effective --source PATH`.

There are exceptions to simple precedence. The client combines project and user sync exclusions. During migration it also preserves old exclusion lists. Boolean flags such as `--delete` opt into behavior. A command-line `--collect` selection replaces a named job's collection list for that invocation. Read [files and artifacts](files-and-artifacts.md) before making an exact or deleting sync your default.

The user profile must be a regular file owned by the current user and must not be group- or world-writable. Prefer mode `0600`. Keep the client configuration tree separate from your checkout. The client rejects overlapping paths to keep private state out of uploads.

## Field reference

| TOML key | Type | Effect |
| --- | --- | --- |
| `version` | Integer | Set to `1`. An unsupported version or an unknown field fails configuration |
| `image` | String | Approved image alias when allocating a new sandbox. Omit to use the controller default |
| `network` | String | Network mode requested for a new sandbox. A host can refuse the requested capability |
| `timeout_s` | Integer | Command timeout in seconds. Use 1 through 60 on the single-host controller |
| `sync.exclude` | Array of strings | Paths or patterns to omit during local selection |
| `sync.exact` | Boolean | Request an exact synchronization check |
| `sync.delete` | Boolean | Permit eligible deletions during synchronization when the user has approved them |
| `env.allow` | Array of names | Choose local variables to forward. Each must exist and pass the client checks |
| `jobs.NAME.argv` | Array of strings | Executable followed by its arguments |
| `jobs.NAME.collect` | Array of strings | Workspace-relative output selections for this job |

## Review a checkout you did not write

Read the job program before executing it. A repository can supply an arbitrary command, even when the command has a familiar name like `test`. Inspect the environment and transfer selections independently.

- A project requesting a network expansion can trigger `approval_required`. Decide whether the task can run offline before granting access. `--network none` makes the choice explicit on a fresh allocation.
- A project requesting deletion requires explicit approval or a trusted profile that permits it. Inspect the plan and preserve remote changes first.
- A requested environment variable requires user approval. The CLI also refuses credential-like names and control variables. A harmless-looking variable name still can contain sensitive content.
- A command against an existing sandbox uses the existing runtime. To change its network access, review the [policy workflow](network-policy.md). To use another image, create a separate sandbox.

Do not add the controller API key to a job. For a guest that needs an authorized upstream request, review [gateway grants](network-policy.md). For an automated test runner that must preserve failure reports, continue to [CI integration](ci.md).

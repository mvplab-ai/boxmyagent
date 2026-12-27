# Contributing to BoxMyAgent

[First contribution](website/pages/contributing.md) · [Source tour](website/pages/code-tour.md) · [Practice change](website/pages/change-guide.md) · [Test selection](website/pages/testing.md) · [Handbook](docs/README.md)

A good first change fixes one observable problem and leaves a small test that would catch it again. You can work on checkout selection, client behavior, documentation or recovery tests without running a cloud machine. Use a local checkout and synthetic inputs.

[Issues](https://github.com/mvplab-ai/boxmyagent/issues) · [Roadmap](ROADMAP.md) · [Developer wiki](wiki/Home.md) · [Security](SECURITY.md)

## Pick a starting point

| If you want to… | Start here | A useful first contribution |
| --- | --- | --- |
| Walk through your first review | [From issue to pull request](website/pages/contributing.md) | Reproduce an issue and define success in the reporter's terms. |
| Understand a request | [Source tour](website/pages/code-tour.md) | Trace a run ID from client submission to artifact recovery. |
| Write a small regression test | [Worked change](website/pages/change-guide.md) | Practice changing a local preview using a temporary fixture. |
| Pick a test environment | [Test matrix](website/pages/testing.md) | Identify the smallest check that would fail for the reported reason. |
| Improve a guide | [Website conventions](website/README.md) | Follow the example from a clean checkout, then fix the first unclear step. |

For suspected data exposure, lost isolation or unauthorized execution, stop and use [SECURITY.md](SECURITY.md). Ordinary issues and pull requests are public. Keep technical disclosure and routine bug triage separate.

## Set up the checkout

Run commands from the directory containing `go.mod`, `Makefile` and `website/`. Start by checking the revision and any local work you need to preserve.

```sh
git status --short --branch
git rev-parse HEAD
```

- **Documentation** uses Python 3.10 or later and Make. No service or package install is needed. If the OpenAPI schema or reference generator changed, run `make docs-reference` and review the generated Markdown diff. Run `make docs-test`, then `make docs`. Open `bin/docs/index.html` for the homepage and `bin/docs/docs/index.html` for the reference.
- **CLI and SDK work** uses Go 1.26.12 or later, a C toolchain for the race detector and SQLite, Python 3.10 or later, and Node.js 22.18 or later with TypeScript support. The installation tests also exercise OpenSSL. Use a reviewed dependency cache or download modules through your normal trusted Go configuration.
- **A real guest** needs a Linux environment. The [Mac setup](website/pages/install.md) uses an existing Podman machine and a cached build image. The [Linux guide](docs/self-host.md) covers a single host. Keep development workloads restricted to trusted fixtures.

For a code change, check the baseline before editing. Fetch dependencies only when needed.

```sh
go mod download
go mod verify
make test
```

If a baseline check fails, record the command, revision, platform and first relevant error. Check the [troubleshooting guide](website/pages/troubleshooting.md). Separate that failure from the behavior you intend to change.

## Describe the problem before the patch

Search existing issues first. Link to the closest report or use the template that fits.

- [Reproducible problem](.github/ISSUE_TEMPLATE/reproduction.md) asks for expected and observed behavior, environment, recovery and cleanup. Include one small fixture and a way to recognize the failure.
- [Workflow request](.github/ISSUE_TEMPLATE/workflow.md) asks what the user needs to accomplish, how they do it today, and what would prove the change helped. Include an interruption case and any runtime limits.

For example, “download failed” leaves the reviewer guessing. “After the disposable cart run reported a saved artifact and removed workspace, downloading into a new directory returned an empty list” identifies the exact boundary to investigate. Keep IDs, logs and paths synthetic or redacted.

## Make one reviewable change

1. Use a topic branch in the authorized repository. Check the issue for any work already in progress. Keep generated files, credentials, snapshots and unrelated cleanup outside the patch.
2. Add the smallest failing regression test beside the affected behavior. Confirm it fails for the intended reason. For a new feature, include the refusal path and the existing behavior callers rely on.
3. Implement the change at the boundary responsible for it. Reuse established validation, retry and cleanup paths. Avoid introducing a dependency when the existing runtime already provides the behavior.
4. Update the nearest example or guide in the same change. When a request or response changes, review the [OpenAPI contract](docs/openapi.json), [CLI](internal/cli/), [Python client](sdk/python/), [TypeScript client](sdk/typescript/) and [MCP adapter](internal/mcp/). Explain which clients are affected.
5. Run the focused test again, then the [appropriate wider checks](website/pages/testing.md). Capture what ran, what was simulated and what still needs a particular host.

## Preserve the safety contract

| If your patch touches… | Show reviewers… |
| --- | --- |
| Submission, retry or cancellation | A lost response preserves the original identity. An unknown outcome stays uncertain. A new request cannot silently repeat the effect. |
| Workspace writes or restoration | A stale generation is refused. Conflicting edits survive. No second writer starts while termination is uncertain. |
| Output or artifact collection | A failed program can still save fresh output. Missing or stale reports stay distinguishable. Cleanup never substitutes for the program result. |
| Keys, agents or network policy | A scoped credential cannot act outside its grant. Expiry and revocation are enforced. No real secret appears in a fixture, report or error. |
| Runtime capabilities | An unsupported request fails before weaker execution is selected. Record the actual runtime, guest image and hardware coverage. |

See [operator checks](docs/security.md) for deployment-specific requirements. Use an authorized disposable host for hardware tests. Do not create shared infrastructure, enable outbound access or publish packages to make an ordinary test pass.

## Submit and follow up

Review both unstaged and staged changes, including new files. The whitespace check alone cannot detect an accidental credential or an unrelated edit.

```sh
git status --short
git diff --check
git diff --cached --check
git diff --stat
git diff --cached --stat
```

Use the [pull request template](.github/pull_request_template.md). Link the issue, summarize the user-visible effect and provide a minimal verification sequence. Include a test that failed before the change, the observed result afterward, remaining gaps and cleanup status. State whether the change affects permissions, disk format, stored state or compatibility. Explain how to return to the previous behavior without losing work.

After review, repeat affected checks on the final revision. Record any change in scope or remaining prerequisite on the issue. Keep sensitive evidence and confidential reports private. Producing a build does not authorize publishing it.

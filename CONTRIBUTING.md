# Contributing to BoxMyAgent

[Find a good first issue](https://github.com/mvplab-ai/boxmyagent/labels/good%20first%20issue) · [Roadmap](ROADMAP.md) · [Source tour](website/pages/code-tour.md) · [Test guide](website/pages/testing.md)

You can improve the CLI, an SDK or the docs on a laptop. The starting checks below use local fixtures. You do not need a cloud account, a controller or a GPU.

## Pick one issue

Read the acceptance criteria and check the assignee, recent comments and linked pull requests. If someone is working on it, offer a separate test or choose another issue. Otherwise, leave a short comment explaining the case you plan to cover. For example, “I’ll test whether the SDK preserves the request ID when a run fails. I’ll also cover a response with no ID.”

If you want to practice first, follow the [local CLI exercise](website/pages/change-guide.md). To propose a different task, [search the issues](https://github.com/mvplab-ai/boxmyagent/issues) and [describe the problem](#describe-the-problem-before-the-patch).

For suspected data exposure, lost isolation or unauthorized execution, follow [SECURITY.md](SECURITY.md) privately. Ordinary issues and pull requests are public.

## Set up the checkout

[Fork BoxMyAgent](https://github.com/mvplab-ai/boxmyagent/fork) on GitHub. Copy the HTTPS clone URL from your fork’s **Code** menu. For the default repository name, replace `YOUR-USERNAME` below with your GitHub name. If you already have a clone, check your local changes and remotes before switching branches.

```sh
git clone https://github.com/YOUR-USERNAME/boxmyagent.git
cd boxmyagent
git switch -c first-contribution
git status --short --branch
git rev-parse HEAD
```

## Run the check for your change

Run one matching command from the directory containing `go.mod` and `Makefile` before editing. Run it again after your change.

| Area | Tools | Starting check |
| --- | --- | --- |
| Documentation and navigation | Python 3.10+ and Make | `make docs-test` |
| Python client | Python 3.10+ | `python3 -B -m unittest discover -s sdk/python -p test_boxmyagent.py` |
| TypeScript client | Node.js 22.18+ with TypeScript support | `node --test sdk/typescript/boxmyagent.test.ts` |
| CLI | Go 1.26.12+ | `go test -count=1 ./internal/cli` |

For docs, run `make docs` and open `bin/docs/index.html`. Check the edited page and its Markdown version. Follow the [website conventions](website/README.md) and run `make docs-reference` if the OpenAPI schema or reference generator changed.

For the wider code suite, `make test` uses all the tools above plus a C toolchain for the race detector and SQLite, and OpenSSL for installer tests. Use `go mod download` and `go mod verify` to prepare the Go modules if needed. A real guest needs a [Linux environment](docs/self-host.md) or the [Mac development setup](website/pages/install.md). Keep development workloads restricted to trusted fixtures.

If a baseline check fails, record the command, revision, platform and first relevant error. Check the [troubleshooting guide](website/pages/troubleshooting.md). Separate that failure from the behavior you intend to change.

## Describe the problem before the patch

Search existing issues first. Link to the closest report or use the template that fits.

- [Reproducible problem](.github/ISSUE_TEMPLATE/reproduction.md) asks for expected and observed behavior, environment, recovery and cleanup. Include one small fixture and a way to recognize the failure.
- [Workflow request](.github/ISSUE_TEMPLATE/workflow.md) asks what the user needs to accomplish, how they do it today, and what would prove the change helped. Include an interruption case and any runtime limits.

For example, “download failed” leaves the reviewer guessing. “After the disposable cart run reported a saved artifact and removed workspace, downloading into a new directory returned an empty list” identifies the exact boundary to investigate. Keep IDs, logs and paths synthetic or redacted.

## Make one reviewable change

1. Keep the diff focused on the issue. Leave out generated build output, credentials, snapshots and unrelated cleanup.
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

Commit the files you reviewed. Confirm that `origin` points to your fork with `git remote get-url origin`, then publish your branch with `git push -u origin HEAD`. Open a pull request from that branch into `mvplab-ai/boxmyagent` on `main`.

Use the [pull request template](.github/pull_request_template.md). Write `Closes #123` with the real issue number when your patch satisfies all the acceptance criteria. For partial work, use `Refs #123` and name the remaining step. Include the original failure, the command a reviewer can repeat, the result after the change, and any untested behavior. See the [first contribution walkthrough](website/pages/contributing.md) for an example.

After review, repeat affected checks on the final revision. Record any change in scope or remaining prerequisite on the issue. Keep sensitive evidence and confidential reports private. Producing a build does not authorize publishing it.

# BoxMyAgent roadmap

Our next priority is a runnable example that tests two agent fixes and retrieves both reports after you close the terminal.

[Good first issues](https://github.com/mvplab-ai/boxmyagent/labels/good%20first%20issue) · [Tasks without a server](https://github.com/mvplab-ai/boxmyagent/labels/no%20server%20needed) · [All milestones](https://github.com/mvplab-ai/boxmyagent/milestones) · [How to contribute](website/pages/contributing.md)

## Choose your first issue

These tasks use local fixtures. You can start on a laptop without a cloud account, controller or GPU. Check the issue for an existing pull request or someone already working on it.

| Skill | First issue | Done when |
| --- | --- | --- |
| Docs | [#1 Compare two inconclusive test reports](https://github.com/mvplab-ai/boxmyagent/issues/1) | A reader can explain why stale XML cannot prove a test passed. |
| Go CLI | [#2 Count excluded checkout entries](https://github.com/mvplab-ai/boxmyagent/issues/2) | A skipped folder counts once, even when it has many files. The manifest stays identical. |
| Python | [#3 Expose the request ID on API errors](https://github.com/mvplab-ai/boxmyagent/issues/3) | Tests cover both a server ID and an error without one. |
| TypeScript | [#4 Validate the command output cursor](https://github.com/mvplab-ai/boxmyagent/issues/4) | A bad cursor sends no request. Valid values still work. |

**New to the project?** Start with [the cart in your browser](website/pages/start-here.md). Two items cost $12. One patch always adds $3 and another uses the shipping fee. Both work for a $3 delivery. Free shipping exposes the wrong fix. The [worked Go example](website/pages/change-guide.md) also walks through issue #2 from the first failing test.

## What works today

[Linux alpha.5](https://github.com/mvplab-ai/boxmyagent/releases/tag/v0.1.0-alpha.5) supports detached runs, report collection and retrieval after workspace removal. The [two-fix guide](website/pages/compare-runs.md) works today with a separately running controller. Keep the run IDs and download important reports within the single-host retention window of 24 hours.

BoxMyAgent is free to self-host. For a reusable Linux workspace, a running web preview or a pool of ready sandboxes, see [when to use Boxfork](website/pages/boxfork-vs-boxmyagent.md). The projects work independently.

## Now · Compare two fixes

Today, readers copy several blocks of shell commands from the guide. [Issue #5](https://github.com/mvplab-ai/boxmyagent/issues/5) packages that workflow so one process can submit both candidates and another can inspect the results later.

- Keep each accepted ID outside the uploaded directories. Preserve the first ID if the second submission fails.
- Retrieve both XML reports without starting another job. Confirm that the flat fee fails only the free-shipping test and the correct patch passes both tests.
- Verify two separate workspaces were removed. A missing or stale report must leave the comparison inconclusive.

Our onboarding target is a first recovered report in under ten minutes on an already configured controller. Report setup time separately. Try the task from the CLI and the Python SDK. [Track the comparison milestone](https://github.com/mvplab-ai/boxmyagent/milestone/1).

## Next · Recover interrupted runs

A dropped response can leave a developer unsure whether a command already ran. The controller may have accepted it before the connection closed. Our priority is preserving that evidence across clients.

- [#6 Reproduce a lost submission response](https://github.com/mvplab-ai/boxmyagent/issues/6). Use a local test server to show that a retry recovers the same run and performs the work once.
- [#7 Test command deadlines](https://github.com/mvplab-ai/boxmyagent/issues/7). Use a fake provider to separate cancellation, timeout and an unconfirmed stop. The command limit remains 60 seconds.

Before proposing a longer deadline, share a synthetic workload that needs it. Explain what should happen on cancellation, a lost exit and cleanup under load. [Track the recovery milestone](https://github.com/mvplab-ai/boxmyagent/milestone/2).

## Research · Measure repeated evaluations

These investigations can start independently. Report negative results as well as improvements.

- [#8 Calculate when the Python cache pays off](https://github.com/mvplab-ai/boxmyagent/issues/8). Start with the checked-in JSON files. The current fixture crosses over at three repair loops. Handle cases where preparation never pays off.
- [#9 Package the inventory replay](https://github.com/mvplab-ai/boxmyagent/issues/9). Turn the [existing walkthrough](website/pages/rl-replay.md) into a tested example that identifies the first changed step.
- [#10 Run the cache comparison on x86-64 Linux](https://github.com/mvplab-ai/boxmyagent/issues/10). If you already have a compatible host, contribute a sanitized result. An issue comment is enough.

Keep the controller startup cost separate from the time to a verified result. Record the image, versions, failed attempts and cleanup. [Track the evaluation milestone](https://github.com/mvplab-ai/boxmyagent/milestone/3).

## Later work on specialized hosts

Only take on these checks if you already have access to a suitable disposable environment. A successful result applies to the tested configuration.

- [Firecracker](website/pages/live-forks.md). Compare a cold start, a files-only fork and a live fork using the same workload. Verify independent writes and cleanup. Live forks remain experimental.
- [Physical GPUs](website/pages/gpu.md). Recheck simultaneous allocation, device visibility, refusal and release for each proposed host and image. The recorded two-card trial used two A100s.
- [Kubernetes](website/pages/kubernetes.md). Demonstrate exclusive volume attachment, recovery after a lost worker and reclamation across two nodes.

## Start work and get it reviewed

1. Check [open issues](https://github.com/mvplab-ai/boxmyagent/issues) for current status. Milestones describe priorities and carry no release dates. Comment with the case you plan to cover so others can coordinate.
2. Follow the [contributor guide](website/pages/contributing.md) to fork and clone the repository. Run the [smallest relevant test](website/pages/testing.md) before changing anything.
3. Send a focused pull request with the issue number, reproduction, expected and actual results, tests, cleanup and any unverified hardware. Keep examples synthetic. Use [private reporting](https://github.com/mvplab-ai/boxmyagent/blob/main/SECURITY.md) for suspected security problems.

## How we decide what ships

For onboarding, we want a developer and a coding agent to find and run the same example independently. For repeat use, the pilot target is for two of three teams to return within seven days, run a different evaluation and identify the correct reports without assistance. Record actual results separately from these targets.

Before release, test the first report, upgrade, rollback and removal without losing operator data. Check dependencies, license notices and generated files for sensitive material. Verify that the private reporting channel works, then check the website, search, offline guide, Markdown, OpenAPI and agent index. Maintainers should verify the final revision and run the [release checklist](https://github.com/mvplab-ai/boxmyagent/blob/main/docs/release.md) before tagging a release. When a starter issue closes, replace its entry here with a new task or remove it.

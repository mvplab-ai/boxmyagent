# BoxMyAgent roadmap

[Issues](https://github.com/mvplab-ai/boxmyagent/issues) · [Developer wiki](wiki/Home.md)

Our first user is an engineer comparing patches proposed by coding agents. The test of success is whether that engineer can close the client, come back later and choose the right patch from the original evidence. The single-host project stays free to self-host.

The [alpha installer](website/pages/install.md) bundles a working example for macOS and Linux. The goals below guide follow-up releases. We welcome [reproducible issues](https://github.com/mvplab-ai/boxmyagent/issues/new/choose) with synthetic data.

## Where BoxMyAgent fits

We prioritize the time it takes to get a verified test result. A developer should be able to tell which patch passed, which report belongs to each attempt and whether cleanup finished. These are the checks behind the goals below.

For interactive workspaces, app previews and pools of ready environments, start with [Boxfork](https://boxfork.dev/). The projects work independently. [Compare the same task in both tools](website/pages/boxfork-vs-boxmyagent.md).

## First-run experience

- **Two fixes, two reports.** Package the [cart comparison](wiki/compare-fixes.md) as a repeatable example. Start on a prepared Linux machine. Detach both runs, reconnect from another terminal and retrieve each XML report by its own ID. Confirm the correct candidate passes, no work was duplicated and no temporary workspace remains.
- **Independent onboarding.** Observe a new developer using only the written guide. Target under ten minutes from a prepared controller to the first recovered report. Record machine setup time separately. Repeat from the Python SDK.
- **Repeat use.** Invite three pilot teams through an approved private process. Look for at least two to return within seven days, run a different evaluation without assistance and identify the correct reports. These are pilot targets. Record actual outcomes separately.
- **Longer jobs.** The current single-host command limit is 60 seconds. Collect a representative workload that exceeds it. Before changing the limit, exercise cancellation, interrupted clients, deadline expiry, lost exits and cleanup under load.

## Runtime qualification

| Area | Evidence needed |
| --- | --- |
| Isolation and recovery | On each supported host, inspect the effective runtime and quotas, interrupt a command, verify its outcome and prove the old writer has stopped before replacement. |
| Live forks | Keep the feature experimental. On a qualified KVM host compare cold start, files-only fork and live fork using the same workload. Record time to a correct result, independent writes, failure handling and cleanup. |
| RL evaluation | Reproduce the [seeded policy](wiki/replay-an-evaluation.md), then try a second environment and identify the first mismatch after deliberate input drift. |
| Physical GPUs | The [two-card trial](proof/gpu/acceptance.json) passed with two A100s. Repeat the [qualification procedure](proof/gpu/README.md#two-card-scheduling) for each candidate host and image. |
| Kubernetes | Recheck the [two-node procedure](proof/kubernetes/README.md#two-node-operator-checks) for each runtime and storage combination. Prove exclusive attachment and independent reclamation. |

Treat hardware qualification as specific to the tested host and image. The CPU-only pilot can run independently of GPU qualification.

## Release checklist

1. Rehearse a clean build from the exact proposed source revision using only this repository. Test installation, the first report, upgrade, rollback and an uninstall procedure that preserves operator data.
2. Review history, dependencies, license notices, sample files and generated site content for sensitive material. Keep build output, credentials, operational logs and personal data out of source control.
3. Test the [contribution instructions](CONTRIBUTING.md) and [confidential reporting path](SECURITY.md) with someone outside the maintainer group. Verify the intended recipients can respond privately.
4. Review the [documentation build](website/README.md). Check HTML, local links, search, Markdown exports, OpenAPI and the agent index. Ask a developer and a coding agent to find and run the same example independently.
5. Review the tested revision, known limits and pilot results before tagging the next release. Follow the [release guide](docs/release.md) to build and check each installer.

## Working agreements

Use the roadmap for priorities and a public issue for sanitized evidence. Include the test environment, expected result, check performed and remaining gaps. Keep detailed logs in restricted storage. Link the fix, regression check and affected guide before marking work verified.

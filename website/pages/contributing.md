# From your first issue to a reviewed change

Turn a user report into a focused patch, verify the behavior and give a reviewer a reproducible way to check the result.

## Choose a task you can finish

Begin with the repository's issue list and `ROADMAP.md`. Read the issue discussion before starting. If someone is already editing the same area, agree on a separate piece of work. A good first contribution has an observable result and a rollback you can describe in one sentence.

| Your environment | Good first task | Evidence to aim for |
| --- | --- | --- |
| Python and Make | Clarify a broken link, a missing prerequisite or a confusing error message in the docs | A working path through the offline site and the same instructions in Markdown |
| A Go development machine | Reproduce a checkout selection or flag parsing problem | A focused test with a tiny temporary directory and no API credentials |
| A prepared Linux development VM | Check a failed run, reattach to its logs and retrieve a report | The original IDs, expected exit code and verified cleanup using synthetic data |
| Access to a qualified runtime | Extend an existing provider check in a disposable project | A positive test, a refusal case and evidence that all trial resources were retired |

If the report involves an exposed credential, unexpected access to a different workspace or a possible isolation failure, stop ordinary triage. Follow the confidential reporting instructions in the checkout's `SECURITY.md`. Read the [security model](security.md) before reproducing anything involving real data.

## Establish the starting point

Use the [installation guide](install.md) to obtain an authorized checkout. Run these commands from its root. Note the branch and exact revision before changing anything.

```sh
git status --short --branch
git rev-parse HEAD
python3 --version
```

Preserve any existing local changes. Use a topic branch for your work. For a documentation correction, Python 3.10 or later and Make are enough to exercise the renderer. For code changes, use the [test matrix](testing.md) to match the toolchain to the area you are editing.

A first pass through the [cart example](quickstart.md) teaches a useful distinction. One test is supposed to fail. The controller can report that failure, save the XML and remove the workspace correctly. Treat each of those as a separate observation. The [two-patch comparison](compare-runs.md) adds a second checkout and a fresh terminal when you need to reproduce a reconnect problem.

## Write a useful issue

Use the **Reproducible problem** template when you can describe a failure. Use **Workflow request** for a missing capability. Both live in `.github/ISSUE_TEMPLATE/`. Keep the title focused on the user action and the unexpected result.

Consider a report about a refused pull preview. Here is how to turn it into a check a second person can run.

- **Title** — A changed checkout can no longer apply an earlier pull preview.
- **Setup** — One disposable named workspace and a text file called `note.txt`. The local copy originally matched the remote copy.
- **Steps** — Change the remote file, preview the pull, then edit the local copy before applying the preview.
- **Expected** — The local edit survives. The client asks for another preview.
- **Observed** — Record the actual client message and whether either copy changed.
- **Cleanup** — Record whether you recovered both versions and removed the test workspace.

This refusal is expected when the local checkout changes after a preview. Read the [workspace guide](workspaces.md) and inspect the relevant test before proposing a fix. If the refusal protected a local edit, the useful change may be to explain how to recover, rather than to remove the check.

## Trace one request

Start with the visible symptom. For a local preview, open `internal/cli/files.go`. For an accepted run with a missing report, follow the [source tour](code-tour.md) from submission to collection. For an API contract change, look at [the HTTP reference](api.md) and the code that reads the response.

Write down one invariant in plain language. For a retry fix, a useful invariant is “the original command ID is returned and the workload writes its marker once.” An HTTP success alone would miss a duplicate write.

## Reproduce before changing code

Use a temporary input directory, a synthetic project and the fewest files needed. Prefer an existing test helper when it exercises the same boundary. Test a negative case alongside the intended success. For example, an authorized file download and a refused read from another project establish different properties.

Run the new check against the unmodified implementation. If it passes immediately, find out whether the behavior is already covered or the test missed the failing path. A missing import or unavailable runtime is a setup failure. Resolve it before treating the test as a reproduction.

The [worked change](change-guide.md) takes this approach with a local JSON preview. It walks through a test, a small implementation and a compatibility check without submitting a job.

## Match the docs to the change

Update the guide where a reader makes the affected decision. A new CLI field needs its location, type, example value and an explanation of what it measures. A new runtime prerequisite belongs before the command that depends on it.

Edit the Markdown in `website/pages/`. Use a single title, a short first paragraph and descriptive section headings. Link to another source page by filename. Use one source line for each paragraph or list item. The renderer supports fenced code and simple tables. For a new page, choose a stable filename and add it to the navigation in `website/build.py`.

```sh
make docs-test
make docs
```

Open `bin/docs/index.html` and follow the documentation link. Search for the term a reader would actually type. Open the affected page, copy its command and inspect the corresponding `index.md`. Verify that the example still makes sense when read without the surrounding website. Keep generated content out of the patch.

## Prepare the pull request

Read the entire diff. Check for changes to ignored-file handling, new network access, credential storage, stale state and cleanup on errors. Include untracked files in your review. Use `git diff --check` and `git diff --cached --check` to catch whitespace errors in both sets of changes.

Use the repository's pull request template. A reviewer should be able to answer each question without guessing.

| Question | Include |
| --- | --- |
| Why change this? | An issue link, one concrete workflow and the user-visible difference |
| What should I run? | Exact commands, the directory to run them from, prerequisites and the expected observation |
| What did you verify? | The revision, tests run, original failure, corrected result and cleanup outcome |
| What remains uncertain? | Skipped checks, untested hosts, changes to privileges or data formats, and the rollback path |

Use short, sanitized evidence. Do not paste keys, private source, raw logs or customer examples into a review. When feedback changes the implementation, rerun the affected tests and update your evidence. If a hardware check remains unavailable, leave its result open and name the missing capability.

## After review

Confirm the final revision still implements the issue's acceptance criteria. Link the review and the updated guide from the issue. Record unresolved follow-up work separately, with the condition that would make it actionable. A merged change does not authorize changing repository visibility, enabling infrastructure or publishing the website.

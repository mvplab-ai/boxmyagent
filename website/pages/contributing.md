# From your first issue to a reviewed change

Pick a task you can test on your laptop, check what happens today and give a reviewer a way to repeat your result.

## Choose a task you can finish

Start with the [roadmap](../../ROADMAP.md) or [good first issues on GitHub](https://github.com/mvplab-ai/boxmyagent/labels/good%20first%20issue). Read the acceptance criteria, comments and linked pull requests. If someone has started, agree on a separate piece of work. Otherwise, comment with the behavior you plan to change and the test you’ll use.

For example, “I’ll check how the SDK handles a missing request ID using a local HTTP fixture. I’ll verify that the original error message survives.”

For suspected data exposure, lost isolation or unauthorized execution, use the [private reporting instructions](https://github.com/mvplab-ai/boxmyagent/blob/main/SECURITY.md). Keep credentials, private inputs and real customer data out of public issues and pull requests.

## Establish the starting point

[Fork BoxMyAgent](https://github.com/mvplab-ai/boxmyagent/fork) on GitHub. Replace `YOUR-USERNAME` with your GitHub name in the clone URL or use the HTTPS URL from your fork’s Code menu. If you have a checkout already, check your local work before creating a new branch.

```sh
git clone https://github.com/YOUR-USERNAME/boxmyagent.git
cd boxmyagent
git switch -c first-contribution
git status --short --branch
git rev-parse HEAD
```

Pick the row that matches your issue. Run the command from the repository root and save the result. These checks need no cloud account or running sandbox.

| Area | Tools | First check |
| --- | --- | --- |
| Documentation | Python 3.10+ and Make | `make docs-test` |
| Python client | Python 3.10+ | `python3 -B -m unittest discover -s sdk/python -p test_boxmyagent.py` |
| TypeScript client | Node.js 22.18+ | `node --test sdk/typescript/boxmyagent.test.ts` |
| CLI | Go 1.26.12+ | `go test -count=1 ./internal/cli` |

The [test matrix](testing.md) covers wider checks and environment requirements. If you have a prepared Linux development host, the [two-patch example](compare-runs.md) demonstrates how to verify a run after its client exits.

## Write a useful issue

Search the [existing issues](https://github.com/mvplab-ai/boxmyagent/issues) first. If you need to [open a new issue](https://github.com/mvplab-ai/boxmyagent/issues/new/choose), choose **Reproducible problem** for a failure or **Workflow request** for a missing capability. Keep the title focused on the user action and the unexpected result.

Consider a report about a refused pull preview. Here is how to turn it into a check a second person can run.

- **Title** — A changed checkout can no longer apply an earlier pull preview.
- **Setup** — One disposable named workspace and a text file called `note.txt`. The local copy originally matched the remote copy.
- **Steps** — Change the remote file, preview the pull, then edit the local copy before applying the preview.
- **Expected** — The local edit survives. The client asks for another preview.
- **Observed** — Record the actual client message and whether either copy changed.
- **Cleanup** — Record whether you recovered both versions and removed the test workspace.

This refusal is expected when the local checkout changes after a preview. Read the [workspace guide](workspaces.md) and inspect the relevant test before proposing a fix. If the refusal protected a local edit, explain how to recover both versions in the guide.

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

Commit the files you reviewed. Check that `git remote get-url origin` points to your fork. Push your branch with `git push -u origin HEAD`. On GitHub, open a pull request into `mvplab-ai/boxmyagent` on `main` and fill in the [review template](https://github.com/mvplab-ai/boxmyagent/blob/main/.github/pull_request_template.md).

Use `Closes #123` with the real issue number if your patch completes the task. For a partial contribution, use `Refs #123` and explain what remains.

| Question | Include |
| --- | --- |
| Why change this? | An issue link, one concrete workflow and the user-visible difference |
| What should I run? | Exact commands, the directory to run them from, prerequisites and the expected observation |
| What did you verify? | The revision, tests run, original failure, corrected result and cleanup outcome |
| What remains uncertain? | Skipped checks, untested hosts, changes to privileges or data formats, and the rollback path |

Use short, sanitized evidence. Do not paste keys, private source, raw logs or customer examples into a review. When feedback changes the implementation, rerun the affected tests and update your evidence. If a hardware check remains unavailable, leave its result open and name the missing capability.

## After review

Confirm the final revision still implements the issue's acceptance criteria. Link the review and the updated guide from the issue. Record unresolved follow-up work separately, with the condition that would make it actionable. A merged change does not authorize changing repository visibility, enabling infrastructure or publishing the website.

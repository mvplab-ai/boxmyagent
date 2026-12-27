# Make a small CLI change from test to review

Practice a small CLI contribution by adding an exclusion count to the local preview, starting with a failing test.

## Define the behavior before editing

This is a proposed patch for your practice branch. The current CLI already returns an `excluded` list. The example adds an `excluded_count` field.

Imagine a developer reviewing a large checkout. They want to see how many entries the scanner skipped without scrolling through the entire list. Counting every file inside ignored directories would force the scanner to enter directories it deliberately skipped.

Use the existing list as the definition of the count. If `.env` and `node_modules` appear once each in `excluded`, the new count should be 2, even if the dependency directory contains thousands of files.

| Input | Expected preview after the patch |
| --- | --- |
| A single selected file | `files` is 1, `excluded` is empty and `excluded_count` is 0. |
| The same file plus one blocked file and one skipped directory | `excluded_count` is 2. The list still contains the same two excluded paths. |
| A directory containing two skipped descendants | The listed parent contributes one entry. Its descendants never enter the manifest. |

Keep the selected file count, byte total, largest-file list and manifest digest stable. Do not add another filesystem traversal or send any additional field to the controller.

## Find both callers

From the checkout root, inspect the two call sites and the function they share.

```sh
git grep -n 't.preview()' -- internal/cli/main.go
git grep -n 'func (t tree) preview' -- internal/cli/files.go
```

In `dispatch`, a plain `sync-plan` returns the local preview directly. In `client.prepare`, `sync-plan --id BOX` adds the same preview under `local` after asking the controller for its plan. Both callers share `tree.preview`. This is a display change, so keep request generation, server-side validation and the HTTP contract untouched.

## Capture the current behavior

Use a temporary folder containing only synthetic inputs. This exercise needs a Go toolchain with the project's modules available locally. It does not require a service URL or credentials. Keep the same terminal open to reuse the fixture.

```sh
sample=$(mktemp -d)
printf 'print(42)\n' > "$sample/main.py"
printf 'fixture\n' > "$sample/.env"
mkdir "$sample/node_modules"
printf 'one\n' > "$sample/node_modules/a.js"
printf 'two\n' > "$sample/node_modules/b.js"
go run ./cmd/boxmyagent --json sync-plan --source "$sample"
```

Inspect the result. The local scanner should select `main.py` and list two excluded entries. Record the `manifest_hash`. Always use synthetic files here. Exclusion rules cannot detect a real secret embedded in normal source code.

## Write a regression test

Create `internal/cli/preview_count_test.go` in your practice branch. The existing `checkout` test helper isolates the working directory, home and configuration. The `write` helper creates a file and reports errors through the test.

```go
package cli

import (
    "os"
    "slices"
    "testing"
)

func TestPreviewExcludedCount(t *testing.T) {
    checkout(t)
    write(t, "main.py", "print(42)\n")
    before, err := scan(nil)
    if err != nil {
        t.Fatal(err)
    }
    if got := before.preview()["excluded_count"]; got != 0 {
        t.Fatalf("empty exclusion count = %v, want 0", got)
    }

    write(t, ".env", "fixture\n")
    if err := os.Mkdir("node_modules", 0700); err != nil {
        t.Fatal(err)
    }
    write(t, "node_modules/a.js", "one\n")
    write(t, "node_modules/b.js", "two\n")
    after, err := scan(nil)
    if err != nil {
        t.Fatal(err)
    }
    preview := after.preview()
    paths, ok := preview["excluded"].([]string)
    if !ok || !slices.Equal(paths, []string{".env", "node_modules"}) {
        t.Fatalf("unexpected exclusions %v", preview["excluded"])
    }
    if got := preview["excluded_count"]; got != len(paths) {
        t.Fatalf("excluded_count = %v, want %d", got, len(paths))
    }
    if preview["files"] != 1 || preview["bytes"] != before.Bytes ||
        preview["manifest_hash"] != before.digest() {
        t.Fatal("excluded paths changed the selected checkout")
    }
}
```

Run only this test and inspect the failure.

```sh
gofmt -w internal/cli/preview_count_test.go
go test -count=1 -v -run '^TestPreviewExcludedCount$' ./internal/cli
```

Before the patch, the first assertion should say `empty exclusion count = <nil>, want 0`. A compile error, a missing dependency or a test filter that matches nothing gives you no evidence about the new field.

## Make the change in one place

In `internal/cli/files.go`, replace only the existing return statement in `tree.preview` with the following map. Keep the code that copies and sorts `top`.

```go
return object{
    "files":          len(t.Manifest),
    "bytes":          t.Bytes,
    "largest":        top[:min(5, len(top))],
    "excluded":       t.Excluded,
    "excluded_count": len(t.Excluded),
    "manifest_hash":  t.digest(),
}
```

The original slice remains available for scripts that inspect individual paths. The extra field uses the length of that same slice, so it follows future changes to the selection rules. A caller that rejects unknown JSON fields may need adjustment. Call out the addition in the review.

## Verify the result and its boundary

```sh
gofmt -w internal/cli/files.go
go test -count=1 -v -run '^TestPreviewExcludedCount$' ./internal/cli
go test -race -count=1 ./internal/cli
go run ./cmd/boxmyagent --json sync-plan --source "$sample"
```

Expect `excluded_count` to be 2. Compare the new digest with the one you saved. Keep the same fixture and checkout settings for both runs. A changed digest means something beyond the preview may have changed.

To check the second caller, use an authorized disposable project and replace `BOX` with a running sandbox's ID. Run `go run ./cmd/boxmyagent --json sync-plan --id BOX --source "$sample"` and inspect `local.excluded_count`. This path contacts the controller and sends the selected manifest. Use the original synthetic fixture. If you only tested the local caller, say so explicitly.

## Finish the documentation and review

Update `website/pages/cli.md` beside the description of `sync-plan`. A concise description for the proposed patch would read “The exclusion count is the number of paths in the excluded list. A skipped directory counts once. When comparing a named sandbox, look under local.” Format the actual field names as inline code. Leave `docs/openapi.json` unchanged because the client constructs this field after the response arrives.

Run `make docs-test` and `make docs`. Check the CLI page in the offline site and its Markdown view. Follow the [test matrix](testing.md) for any additional changes. Inspect `git status --short` for the new test file and `git diff --check` for formatting issues.

In the pull request, show the same fixture before and after, the stable digest, the two affected JSON locations and which ones you exercised. The patch can be reversed by removing the added field and corresponding test and guide text. No stored data migration is needed. Remove only the temporary sample you created when you are finished.

Return to [Contributing](contributing.md) for the review process or the [source tour](code-tour.md) to follow an actual upload.

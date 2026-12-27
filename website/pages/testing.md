# Choose the right test for a change

Choose a test that exercises the behavior you changed. Learn which checks need a Linux guest, a model, a cluster or physical hardware.

## Check the environment first

Run commands from the checkout root. Choose only the tools relevant to your change. The documentation renderer needs Python 3.10 or later and Make. The Go module requires Go 1.26.12 or later. The race detector and SQLite build need a C toolchain. The TypeScript tests use Node.js 22.18 or later with native TypeScript support.

```sh
go version
go env GOOS GOARCH CGO_ENABLED
python3 --version
node --version
```

Check the revision with `git rev-parse HEAD`. Use a clean local configuration and synthetic credentials. Remove unrelated test overrides from your shell before running the default checks. In particular, leave hardware-specific environment variables unset until you have a dedicated test installation.

## Choose a starting check

| What changed | First command | Observation that matters |
| --- | --- | --- |
| Markdown, navigation or the website renderer | `make docs-test` | Private and export builds produce complete links, distinct landing and reference pages, and the intended indexing controls. |
| Checkout scan or local previews | `go test -count=1 -run TestScanUntrusted ./internal/cli` | The fixture keeps excluded inputs out and rejects unexpected symlinks. |
| Submission and resume | `go test -count=1 -run TestReplayAndResume ./internal/cli` | The client can reconstruct the pending request without saving forwarded values. |
| Request identity across replacement | `go test -race -count=1 -run TestLostResponseAndReplacement ./internal/server` | An exact retry recovers the original command. A changed request or stale generation is refused. |
| Report selection | `go test -count=1 -run TestArtifactStatus ./internal/workspace` | Collection distinguishes new content from missing or stale output. |
| Output retention and reconnects | `go test -race -count=1 -run TestOutput ./internal/server` | The stream cursor advances across gaps and includes the terminal event. |
| Managed tool actions | `go test -race -count=1 ./internal/agent ./internal/server` | Uncertain actions keep their history, and stale work cannot acquire a replacement workspace. |
| RL environments | `python3 -B -m unittest discover -s sdk/python -p test_rl.py -v` | A fresh episode starts with the correct identity. An unconfirmed action stays blocked. |
| Website API reference | `python3 -B -m unittest discover -s sdk/python -p test_openapi.py -v` | The contract's paths and references are consistent. Also run `make docs-test` to check the generated reference. |

A test filter that matches nothing can exit successfully. Add `-v` to a Go test and look for the intended test name. A focused pass is useful evidence for that particular boundary.

## Run the portable suite

```sh
go mod verify
make test
```

Use `go mod download` first if the machine has an empty cache and you are authorized to fetch the pinned modules. Check that the command leaves the expected module files unchanged.

The Makefile runs module verification, Go vet, Go race tests, Python tests for the workload and installer, SDK and Firecracker fixtures, and Node's TypeScript tests. Keep OpenSSL available for certificate fixtures. Some tests create temporary files or bind local loopback sockets. A hardware-specific skip means that capability remains untested.

Use these commands when you want to isolate a client failure.

```sh
python3 -B -m unittest discover -s sdk/python -v
node --test sdk/typescript/*.test.ts
```

Both clients have contract tests. A local response fixture can exercise a redirect or a stale generation. A Linux run is still needed to prove a real guest produces a downloadable report.

## Exercise the Linux path

The development commands below use a running Podman machine. Check the [Mac setup](install.md) for SSH access, unprivileged namespaces and bubblewrap. The build script uses a cached Go image, read-only source and module mounts, and an offline compiler. A host Go module download and a cached container image are separate prerequisites.

| Command | What runs | What to inspect |
| --- | --- | --- |
| `make demo` | A temporary Linux controller, CLI, SDKs, scoped MCP calls and recovery exercises | The expected cart failure yields XML. A disconnected client can recover the original result. Check the cleanup messages. |
| `make local` | An interactive client shell with a temporary checkout and controller | Inspect one behavior manually. Copy needed evidence out before exiting the shell. |
| `make verify-linux` | Guest, runtime and filesystem bridge tests inside the Linux VM, plus optional capability checks | Confirm the actual guest channel and process cleanup. A disabled GPU or VM capability is an unqualified result. |
| `make verify-fork` | Controller fork tests and a portable supervisor fixture using the Linux controller adapter | Check durable decisions and interruption handling. This does not boot a real microVM. |
| `make agent-demo` | A managed session using a local model fixture | Verify one tool effect and the recorded outcome on replay. |
| `make verify-ollama` | A managed session against an existing local `qwen3.5:9b` model | Verify the model was available locally and the session completed. The script does not fetch a model. |

On a prepared Linux host without a Podman machine, follow [Self-hosting](self-host.md) and exercise the [quickstart](quickstart.md) against a disposable project. Keep the controller separate from the reconnecting client. Record which route you actually used.

## Know what the broader suite proves

`make verify` combines the portable suite, demo, managed model fixture, GPU client fixtures, website checks, Kubernetes policy tests and offline Helm validation. It requires the development VM and Helm. It does not automatically run `verify-linux`, `verify-fork`, `verify-kind` or `verify-ollama`.

For a docs-only change, use `make docs-test` and then `make docs`. Inspect `bin/docs/index.html`, navigate to `bin/docs/docs/index.html`, search for a new phrase and open the article's Markdown. A page can render correctly while a copied command is wrong. Try the command in the stated directory, with the stated prerequisites.

## Qualify optional capabilities separately

Only use authorized disposable machines or projects. Document the CPU architecture, kernel, image digest, runtime and storage configuration that produced the result. Never relax a failed check to make the summary green.

| Claim | Required evidence |
| --- | --- |
| A live child preserves memory | Follow the [Firecracker guide](firecracker.md) and [live fork exercise](live-forks.md) on x86-64 Linux with KVM. Show independent input and output, file isolation, and confirmed retirement after interruption. |
| An assigned GPU can run compute safely | Follow [GPU workloads](gpu.md) with the physical device, reviewed driver, Docker and gVisor. Include the CPU-only control, correct compute output, permission denial and release. A test with two simulated device IDs cannot prove simultaneous hardware use. |
| A workload can move through Kubernetes safely | Start with `proof/kubernetes/validate.sh` for offline chart checks. `make verify-kind` creates a disposable local cluster and can pull a missing image. Use [Kubernetes](kubernetes.md) for independent node, runtime, volume, network and fencing checks. |
| A host supports a stated concurrency level | Follow [Benchmarks](benchmarks.md). Show the interval when jobs actually overlapped, correct per-workspace results, overflow refusal and the final active count. Report what other workloads shared the host. |

## Diagnose a failure without obscuring it

1. **Find the first failing command.** Record the test name and the smallest useful error. A failed image lookup before guest boot says nothing about the program inside the guest.
2. **Run that check by itself.** Use `-count=1` to bypass cached Go test results. For a suspected race, repeat the focused case with `-race -count=5`. Treat an intermittent failure as unresolved until you understand it.
3. **Identify the last confirmed state.** A run stuck in `needs_sync` is still waiting for input. A missing terminal receipt after dispatch requires investigation before repeating the command. Compare the [error reference](errors.md) with the [recovery steps](troubleshooting.md).
4. **Check cleanup.** Compare the original sandbox or operation ID with its final state. Preserve a quarantined workspace for the operator. Use the recorded identity to distinguish this trial from another person's work.
5. **Return to the wider test.** Confirm the fix with the same scenario and the adjacent failure case. Include both results in the [review](contributing.md).

If a timing-sensitive test fails under load, identify the event that should unblock it. For example, a recovery test can wait for an actual request for fencing evidence before withholding the reply. Keep a bounded timeout and assert that the controller still refuses a replacement. Simply waiting longer cannot establish that safety property.

## Report evidence reviewers can use

Include the exact revision, OS and architecture, backend and command, which fixtures or physical devices were involved, the observed result, and remaining work. If a check was skipped, write down its prerequisite. Keep secrets, device identifiers and complete logs out of the report. An example of a precise limitation is “CLI and controller tests passed with a simulated two-device inventory. Physical overlap was not measured.”

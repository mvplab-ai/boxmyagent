# Run a test and recover its report

Run the cart tests in a Linux sandbox. Recover the report from a deliberate failure, fix one line and check that both tests pass.

## Before you type anything

**Prefer an automatic run?** [Get the alpha installer](https://github.com/mvplab-ai/boxmyagent/releases/tag/v0.1.0-alpha.2) and follow [Run the bundled demo](install.md#run-the-bundled-demo). It checks both versions and removes the temporary data at the end. Stay on this page if you want to fix the cart and save the reports yourself.

If you only want to see the idea, [try the browser example](start-here.md) or [watch a demo](demos.md). The steps below send a small project to a running service. You need a terminal and the sample files. You do not need an AI account, GPU or Python package for the sample.

A terminal is the window where you type commands. The shell is the program that runs them. Use an interactive shell on macOS or Linux and keep the same window open. Copy one block at a time. If a setup command fails, stop at that line and [check the symptom](first-error.md).

## Choose a starting point

Use the [native installer](install.md#install-with-curl) and [unpack the sample](install.md#unpack-the-sample-and-sdks). Start in the new kit directory. Contributors can start in a [source checkout](install.md#get-the-source) containing `Makefile` and `go.mod`. In either case, check that you can see the sample.

```sh
pwd
ls examples/first-run/run_tests.py examples/first-run/tests/test_total.py
```

Run **one** setup below. Each ends in a temporary copy of the sample. `CART_ROOT` keeps the path back to the kit or checkout. If a Mac helper already opened a shell in the cart sample, skip setup and [check your connection](quickstart.md#check-the-project-and-upload-selection).

### Existing controller

Follow [Installation](install.md) for the client. Use your existing CLI login or set `BOXMYAGENT_URL` and provide `BOXMYAGENT_API_KEY` through your secret manager. Use HTTPS outside loopback. Ask for a disposable project with a Python 3 guest and permission to create, upload, execute, read and export. The next block copies the sample without modifying the original.

```sh
export CART_ROOT="$PWD"
cart=$(mktemp -d "${TMPDIR:-/tmp}/cart.XXXXXXXX")
cp -R examples/first-run "$cart/source"
cd "$cart/source"
```

### Mac with a Podman machine

Check the [Mac prerequisites](install.md#try-a-disposable-session-on-macos). Use Python 3.10 or later and a running Podman machine with a shared home directory, SSH, user and network namespaces, bubblewrap, util-linux and Python 3. Its architecture must match your kit. The packaged Linux controller needs glibc 2.34 or later inside the VM.

From the **unpacked Mac kit**, run these commands to open a disposable shell in a copy of the sample. The helper configures the credentials. Continue at [Check the project and upload selection](quickstart.md#check-the-project-and-upload-selection) in that shell.

```sh
export CART_ROOT="$PWD"
python3 -I -B scripts/local.py
```

From a **source checkout**, use the following commands instead. This optional path needs the cached Go build image and matching Go toolchain.

```sh
export CART_ROOT="$PWD"
go mod download
make local
```

### Linux without a controller

For this trusted example use a non-root account, Python 3.10 or later, util-linux, bubblewrap and working unprivileged user and network namespaces. Use a fresh shell and an unused port 8787. This development backend shares the host kernel. For persistent service setup, follow [Self-hosting](self-host.md).

The unpacked Linux kit already includes `bin/boxmyagentd` and the client. The packaged controller needs glibc 2.34 or later. From a **source checkout only**, use Go 1.26.12 or newer, Make and a C compiler and run `make all` first.

The commands below create a private temporary directory, issue a development key and start a background controller accessible only from this machine. Keep the key and master file outside the sample.

```sh
umask 077
export CART_ROOT="$PWD"
export PATH="$CART_ROOT/bin:$PATH"
cart=$(mktemp -d "${TMPDIR:-/tmp}/cart.XXXXXXXX")
boxmyagentd init --data "$cart/data" --master-key "$cart/master" \
  --project cart > "$cart/key"
boxmyagentd serve --dev --backend local --listen 127.0.0.1:8787 \
  --data "$cart/data" --master-key "$cart/master" > "$cart/server.log" 2>&1 &
cart_pid=$!
export BOXMYAGENT_URL=http://127.0.0.1:8787
export BOXMYAGENT_API_KEY="$(cat "$cart/key")"
cp -R examples/first-run "$cart/source"
cd "$cart/source"
```

## Check the project and upload selection

You should now be in the folder with `run_tests.py`. The first command below checks the sample files. The second contacts the controller. The third previews the files the client would send, without uploading them.

```sh
ls run_tests.py tests/test_total.py
boxmyagent doctor
boxmyagent sync-plan
```

Look for `"ok": true` and the expected project. If you started the Linux process above, the project is `cart`. If it is still starting, wait a moment and repeat the health check. If it fails to start, inspect `"$cart/server.log"` locally. The local sync plan lists the largest files. In this small sample you should see `run_tests.py` and `tests/test_total.py`. Stop if it lists unrelated files. The controller data and keys must stay outside the upload directory.

![The two items cost 5 and 7. Their subtotal is 12. The paid-shipping test expects 15, but the first run omits the 3 shipping fee. Adding the actual fee also keeps the free-shipping total at 12.](figures/cart-total.svg)
Compare both tests. A fixed surcharge would correct the paid order and break the free one.

## Run the sample

The cart contains items priced at 5 and 7. The sample tests free shipping and a shipping fee of 3. Both orders currently return 12. The second one should cost 15.

```sh
boxmyagent run --collect reports/tests.xml -- python3 -B run_tests.py
```

**Expect exit code 1 and `12 != 15`.** The free-shipping test passes and the paid-shipping test fails. The CLI returns the program's exit code. This is why the walkthrough uses an interactive shell.

| Part of the command | What happens |
| --- | --- |
| `boxmyagent run` | Send selected files to a new temporary workspace and run a command there. |
| `--collect reports/tests.xml` | Save this file from the guest before cleanup, even when a test fails. |
| `--` | End the options for BoxMyAgent. Everything afterward belongs to the guest program. |
| `python3 -B run_tests.py` | Run the sample using Python's built-in test library without writing bytecode files. |

Copy the `run_` and `cmd_` IDs printed by the CLI. A run owns the upload and collected reports. The command owns the process and its output.

## Recover the report

Replace each `run_ID` below with the complete value starting with `run_`. Replace `cmd_ID` with the value starting with `cmd_`. If the command ID scrolled past, the status response includes `command_id`. Use an unused directory for the download. If you missed both IDs, [check the original submission](first-error.md) before starting another.

```sh
boxmyagent status run_ID
boxmyagent logs cmd_ID --follow
boxmyagent artifacts run_ID --out ./test-results
cat ./test-results/reports/tests.xml
```

| Field | Expected | What it tells you |
| --- | --- | --- |
| `state` | `failed` | A test failed. |
| `artifact_status` | `saved` | The controller retained the new report. |
| `cleanup_status` | `removed` | The temporary workspace is gone. |

The final command displays a local copy of the XML, a text file that records the test results. Find `tests="2"` and `failures="1"`. The test report is an **artifact**, a file saved separately from the workspace. The [diagrams](diagrams.md) show how the client and service fit together.

The single-host service keeps artifacts for 24 hours while its data is available. Download anything you need before closing a disposable controller.

## Fix the cart

Run `pwd` to find the temporary copy and open its `tests/test_total.py` in a text editor. Keep both test assertions unchanged. Change `return sum(prices)` to `return sum(prices) + shipping`. Run the same command again.

```sh
boxmyagent run --collect reports/tests.xml -- python3 -B run_tests.py
```

Expect a new run ID, two passing tests and exit code 0. The first report still shows the original failure. To keep both, replace `run_FIXED` with the second run ID and download the result to a different directory.

```sh
boxmyagent artifacts run_FIXED --out ./test-results/fixed
cat ./test-results/fixed/reports/tests.xml
```

Look for `tests="2"` and `failures="0"`. Try [comparing two proposed fixes](compare-runs.md) to see why adding a fixed fee would break free shipping.

## Finish or continue

Before removing the temporary directory, copy both reports outside it. On a cloud VM, download the reports to your own computer before deleting the VM. The automatic `--demo` command verifies both files and discards them. Use the manual run above when you need to keep them.

For short exercises with answers, start with [Practice](practice.md). To keep using the current service, return to the kit or checkout root with `cd "$CART_ROOT"`. Try [your first Python run](first-python.md), [your first TypeScript run](first-typescript.md) or a [named workspace](workspaces.md). See the [CLI guide](cli.md) and [SDKs](sdk.md) for more options.

If cleanup is pending or the command outcome is unknown, follow [Troubleshooting](troubleshooting.md) before starting new work. When you are finished, use the cleanup instructions for your setup only.

- **Configured service.** Keep the reports you want, then remove your temporary cart copy. Leave the operator's service running.
- **Mac.** Copy reports outside the temporary shell's directory and type `exit`. The helper stops its controller and removes its temporary state.
- **Linux.** Only if you started the private controller above and it is still running, run the following commands in the original shell. They stop the process identified by `cart_pid` and clear the temporary credentials from this shell. After verifying it stopped, remove the printed temporary directory, including its two private keys.

```sh
cd "$CART_ROOT"
kill "$cart_pid"
wait "$cart_pid"
unset BOXMYAGENT_API_KEY BOXMYAGENT_URL
printf 'Temporary directory %s\n' "$cart"
```

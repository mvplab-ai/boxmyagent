# Is my first run broken?

The cart deliberately fails one test. Use the last confirmed result to decide whether to collect the report, reconnect or stop.

## Find your symptom

| Last thing you saw | What to do next |
| --- | --- |
| Python or Node cannot import the SDK | [Check the package and its version](first-error.md#the-sdk-import-fails). |
| The shipping buttons or downloaded sample XML | You are in the browser exercise. There is no run ID to retrieve. |
| GitHub refused the download, verification failed or the installer stopped | [Check the installer](first-error.md#the-installer-stopped) before running any binary. |
| `command not found` or a missing file | Check your terminal and current directory below. |
| `doctor` cannot connect, or it shows the wrong project | Check the controller before uploading any files. |
| `12 != 15` and exit code 1 | Check the report. This is the expected first result. |
| A `run_` ID and a closed terminal | Inspect that original run. Avoid submitting it again. |
| A saved report but no file on your laptop | Download the file using the run ID. |
| An unknown outcome or a quarantined workspace | Stop and preserve the original evidence. |

## The browser exercise has no ID

The [homepage](home.md) computes the cart example in your browser. Enable JavaScript for this local page if the controls do not respond. Check your browser's downloads for `boxmyagent-sample.xml`. A plain Markdown view shows instructions rather than interactive controls. Use the built homepage or read the [practice answer key](practice.md).

For a real run ID, start the [terminal quickstart](quickstart.md). A browser download and a controller artifact are separate files.

## The installer stopped

- **GitHub returns 404 or access denied.** Check the tag and filename. The helper and Linux installers use [v0.1.0-alpha.6](https://github.com/mvplab-ai/boxmyagent/releases/tag/v0.1.0-alpha.6). The helper selects [v0.1.0-alpha.2](https://github.com/mvplab-ai/boxmyagent/releases/tag/v0.1.0-alpha.2) for macOS. If your network blocks command-line downloads, use [the browser instructions](install.md#download-in-a-browser).
- **Missing file or checksum mismatch.** Stop. Never make the file executable or run it after a failed check. Download a fresh installer and its matching [Linux checksums](https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.6/SHA256SUMS) or [macOS checksums](https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.2/SHA256SUMS), then repeat [verification](install.md#download-and-verify-the-installer). If it fails again, tell the maintainer which asset failed.
- **Wrong processor or operating system.** Compare `uname -s` and `uname -m` with the [asset table](install.md#download-in-a-browser). On a Mac, also check that the Podman machine uses the same architecture before running a demo.
- **macOS blocks the executable.** The Mac installer has no Developer ID signature or notarization. Leave the system protections enabled. Ask your administrator whether this build is approved or use the [reviewed source path](install.md#get-the-source) if permitted.
- **`install.sh` already exists.** Use a fresh directory for the release download. If you already have the trusted helper, run it in its own directory. The manual verification path uses `"$installer"` instead of `sh install.sh`.
- **The existing client differs.** Inspect the files in your chosen prefix. You can [choose another destination](install.md#change-the-destination-or-update). Use `--replace` only for an intentional upgrade of files you own. Never use `sudo` with the native installer.
- **The version looks older than expected.** The macOS installer is pinned to `v0.1.0-alpha.2`. On Linux, run `command -v boxmyagent` and `boxmyagent --version` to check which copy your shell selected. To check the Linux service version, run `bin/boxmyagentd --version` in the Linux kit and confirm the running controller uses that binary. [Update client, controller and SDK copies separately](install.md#change-the-destination-or-update).
- **The Python cache has no effect.** Use a Linux controller from alpha.5 or later with `serve --dev --backend local --local-python-cache`. Select `-X pycache_prefix=/tools/pycache` on the guest Python command too. A machine with valid bytecode may gain little. [Check your imports and the cache mount](runtime-contract.md#optional-local-python-bytecode-cache).

## The SDK import fails

- **Python cannot find the package.** From the active virtual environment, run `python3 -m pip show boxmyagent`. For alpha.6, look for version `0.1.0a6`. Check `python3 -c 'import boxmyagent; print(boxmyagent.__file__)'` if an older checkout shadows the installation.
- **Node cannot find the package.** Run `npm ls boxmyagent` in the application directory. For the npm build use `import { Client } from 'boxmyagent'` in an ES module. A relative path ending in `boxmyagent.ts` loads a source copy.
- **The registry cannot find the prerelease.** Check the [exact version for your language](install.md#install-an-sdk) and your configured registry. You can also use the [bundled SDKs](install.md#unpack-the-sample-and-sdks).
- **Health works but checkout or download fails.** Check `command -v boxmyagent` and `boxmyagent --version` from the process environment. These file operations call the CLI. A successful import or remote health check only verifies part of the setup.

## The terminal cannot find the tool or sample

Run these checks in the terminal where you expected to use the CLI.

```sh
command -v boxmyagent
pwd
ls run_tests.py tests/test_total.py
```

If the first command prints no path, return to [Installation](install.md). If the verified installer succeeded, run `export PATH="$HOME/.local/bin:$PATH"` in the current terminal for the default destination. Confirm with `boxmyagent --version`. A client built in the checkout lives in its `bin` directory. Changing directories can break a relative path. Use the absolute path from the installation guide.

These checks read only the local machine. The default installation adds the CLI and MCP adapter. To get the sample, [unpack the kit](install.md#unpack-the-sample-and-sdks). If you can see `examples/first-run` in the kit or source checkout, follow the [sample copy step](quickstart.md#choose-a-starting-point). The interactive Mac helper opens directly in the temporary copy. Do not run a checkout upload from a home directory just to see whether the tool works.

## The demo finished or stopped early

A successful `--demo` reports **Both tests passed** and **Demo complete**. It removes its controller, keys and reports. Your terminal will have no active project from that demo. Use the [manual quickstart](quickstart.md) to inspect a run or keep a report.

If it stopped early, [check the runtime requirements](install.md#run-the-bundled-demo). On Linux, confirm glibc 2.34 or later with `getconf GNU_LIBC_VERSION` and check `/usr/bin/python3`, `bwrap`, `unshare` and support for unprivileged user and network namespaces. On a Mac check the same tools and glibc version inside the running Podman machine and confirm SSH and shared home access. The bundled demo does not need a Go image.

If the Linux namespace probe fails, check whether the host permits unprivileged user and network namespaces. Ubuntu can restrict user namespaces through [AppArmor](https://documentation.ubuntu.com/release-notes/24.04/). The demo also needs bubblewrap with `--disable-userns` and `--sync-fd`. Use a compatible development VM or ask your administrator to review the controller’s permissions. The installer leaves system policy unchanged.

## The controller is unreachable

Installing the client alone starts no service. First [connect to your project](install.md#connect-to-a-private-controller) or [start a temporary controller](quickstart.md#choose-a-starting-point).

```sh
boxmyagent doctor
```

- **Connection refused.** Confirm that the intended controller is running. Keep any required tunnel open. If you just started the temporary Linux controller, give it a moment and repeat only the health check. Inspect `"$cart/server.log"` locally if it still fails.
- **Missing credentials or `unauthorized`.** Use the same shell that started the demo, or check the URL and project key supplied by your operator. Never print the key to diagnose it.
- **Wrong project or `forbidden`.** Stop. Confirm the approved project and the required permissions with its operator. A different key may select a different project.
- **Certificate error.** Verify the address and trusted issuer with your operator. Keep certificate verification enabled.
- **The Mac helper stopped before opening a shell.** Check the running VM and required tools in [Installation](install.md). For `make local` from a source checkout, also check the cached build image. If you already exited the disposable shell, its controller and temporary records are gone.

When the health check succeeds, inspect `boxmyagent sync-plan` in the sample directory. A local preview can succeed even if the controller is down.

## A test failed or the connection dropped

If you saved an ID, replace `run_ID` with the full value. The status response includes the corresponding `command_id`. Substitute that value for `cmd_ID`.

```sh
boxmyagent status run_ID
boxmyagent logs cmd_ID --follow
```

| What the record says | Interpretation | Safe next step |
| --- | --- | --- |
| `failed`, exit 1 and `12 != 15` | The original cart omitted shipping. | Retrieve the XML, then change the temporary copy. |
| `succeeded`, exit 0 on the first try | You may be using an already corrected sample. | Inspect `tests/test_total.py` and the test count before starting a new run. |
| `needs_sync` | The run was accepted and still needs input. | From the same unmodified checkout, use `boxmyagent resume-run run_ID`. |
| `running` or `collecting` | The original job is still active. | Wait and recheck its status. |
| `interrupted` with `outcome` of `unknown` | The controller lacks a confirmed exit. | Check the last output and any external effects with the operator. |

If you lost the initial response and have no ID, read [recovering a submission](troubleshooting.md) before using `boxmyagent resume-run --last`. That command can recover a pending request with its original key. It relies on the same client state, credentials and checkout. Do not use it after submitting unrelated work.

## The XML is missing

List the original run's retained files first.

```sh
boxmyagent artifacts run_ID
```

A `saved` result means the controller recorded an artifact. To copy it locally, choose a fresh directory. The command below assumes `./recovered-cart` is unused.

```sh
boxmyagent artifacts run_ID --out ./recovered-cart
cat ./recovered-cart/reports/tests.xml
```

If the destination file already exists, keep it and choose another directory. If the list is empty, check the collection status and whether the report expired. A `stale` file had unchanged content. A `missing` result means the expected fresh output was absent. The single-host controller retains reports for 24 hours while its data is available. See [files and artifacts](files-and-artifacts.md).

## When to ask for help

If cleanup remains pending, the original writer cannot be confirmed stopped, or a workspace is quarantined, leave the storage intact. Give the operator the approximate time, operating system, backend, original IDs and a sanitized error message. Keep credentials, raw logs, private files and environment dumps out of support requests.

Use the [error reference](errors.md) for exact API codes or [troubleshooting](troubleshooting.md) for sync, generation and recovery problems.

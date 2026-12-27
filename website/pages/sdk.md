# Python SDK

Run a local checkout from Python, save its run ID, then retrieve a test report after the temporary sandbox is gone. For repeated work, create a sandbox once and send it commands or individual files.

## Set up the client

Use Python 3.10 or newer. The HTTP client uses the standard library. Use the matching [CLI](cli.md) for checkout selection, uploads and artifact downloads.

In an application with an active virtual environment, install the [PyPI client](install.md#python-from-pypi). The same distribution includes `boxmyagent_rl` for [reinforcement learning](rl.md).

```sh
python3 -m pip install boxmyagent==0.1.0a6
```

For the [unpacked kit](install.md#unpack-the-sample-and-sdks) or source checkout, skip pip and run `export PYTHONPATH="$PWD/sdk/python"` from its root instead. Avoid combining the two setups in one shell. The remaining examples use the kit or checkout for the cart files.

Start a controller using the [quickstart](quickstart.md). Run these commands from the repository root in a shell where your launcher has set `BOXMYAGENT_URL` and `BOXMYAGENT_API_KEY`. If you used `make local`, change back to the checkout root **inside that new shell** to keep the disposable credentials. Use HTTPS outside loopback. Keep the key out of source files and command arguments.

```sh
python3 -B -c 'from boxmyagent import Client; print(Client().request("GET", "/health").ok)'
```

Expect `True` on a ready controller. Before running the cart, [install the CLI](install.md) or use `export PATH="$PWD/bin:$PATH"` from the kit root. Pass `Client(cli="/absolute/path/to/boxmyagent")` to select a trusted binary explicitly. The client adds `/v1` to API paths.

## Submit a checkout and recover its report

Use the unmodified sample and a guest image with Python 3. Save this as `check_cart.py` in the repository root and run `python3 -B check_cart.py`. The key needs `create`, `read`, `exec`, `upload` and `export` for this workflow.

```python
from pathlib import Path
from xml.etree import ElementTree
from boxmyagent import Client

client = Client()
run = client.runs.submit(
    source="examples/first-run",
    argv=["python3", "-B", "run_tests.py"],
    collect=["reports/tests.xml"],
    exact=True,
    timeout=60,
)
print("Run ID", run.id, flush=True)
result = client.runs.get(run.id).wait(timeout=90)
print(result.state, result.exit_code, result.artifact_status, result.cleanup_status)

if "reports/tests.xml" not in {a.path for a in run.artifacts.list()}:
    raise RuntimeError("Report unavailable. Inspect the command output.")
destination = Path("test-results") / run.id
run.artifacts.download(destination)
report = ElementTree.parse(destination / "reports/tests.xml")
print("Failures", report.getroot().get("failures"))
```

**One failure is expected.** The sample cart omits shipping. The command exits with code `1` and the XML should show one failure. A failed command can still produce a valid report. The run ID makes the download directory unique. A second download of the same report needs a fresh destination.

## Work in a persistent sandbox

This example creates its own workspace, writes a file, reads command output and verifies deletion. It also needs `files` and `destroy`. Use a disk size accepted by your host. A host with fixed storage slots may require a different size.

```python
from boxmyagent import Client

client = Client()
created = client.create(disk_mb=1024).wait(timeout=60)
if created.state != "succeeded":
    raise RuntimeError(created)
box = created.sandbox_id
print("Sandbox ID", box, flush=True)
try:
    client.write_file(box, "note.txt", b"first observation\n")
    generation = client.sandbox(box).generation
    cmd = client.exec(box, ["cat", "note.txt"], generation=generation, wait=False)
    print("Command ID", cmd.id, flush=True)
    final = cmd.wait(timeout=90)
    for event in cmd.output(after_seq=0)["items"]:
        if event.type == "output":
            print(event.data, end="")
        elif event.type == "gap":
            print("Missing output", event.reason)
    if final.exit_code != 0:
        raise RuntimeError(final)
    assert client.read_file(box, "note.txt") == b"first observation\n"
finally:
    cleanup = client.lifecycle(box, "destroy").wait(timeout=60)
    if cleanup.state != "succeeded":
        raise RuntimeError(cleanup)
```

The generation guard prevents a command from silently running in a replacement workspace. A `generation_changed` response calls for inspecting the current sandbox and its recovery details before deciding what to do. For a report-producing job on files already in a retained sandbox, pass `sandbox_id` to `runs.submit` and omit `source` and sync flags.

## Reconnect without rerunning work

Python wait durations and command timeouts use seconds. A wait expiring leaves the command's own deadline in force. Reconnect from another process with the same controller and credentials.

| Saved value | Next call |
| --- | --- |
| Run ID | `client.runs.get(run_id).status()` |
| Command ID | `client.command(command_id).output(after_seq=cursor)` |
| Operation ID | `Operation(client, operation_id).wait(timeout=60)` after importing `Operation` from `boxmyagent` |

Start the cursor at zero. Persist each event's `seq` after processing it, including gaps. An `unknown_tail` means the controller may have lost the last output. Check `outcome` and `retry_safe` before issuing another command. Use `run.cancel()` to request cancellation and inspect the final state afterward.

If submission raises `APIError`, inspect `code`, `request_key` and `run_id`. For an interrupted checkout upload, use `boxmyagent resume-run RUN_ID` from the original checkout with the same key. Only use `--last` after identifying the intended saved request. See [troubleshooting](troubleshooting.md) for recovery and [workspaces](workspaces.md) for sync and pull.

For agent workflows, continue with [managed sessions](managed-agents.md) or [reinforcement learning environments](rl.md).

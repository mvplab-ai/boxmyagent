# BoxMyAgent Python SDK

Run tests in Linux sandboxes on your own infrastructure, reconnect to a run by ID and retrieve its reports after workspace cleanup. This package includes the Python client and reinforcement learning helpers. Both use the Python standard library.

## Install

Use Python 3.10 or later in a virtual environment. This project is in alpha.

```sh
python -m pip install --pre boxmyagent
python -c 'from boxmyagent import Client; from boxmyagent_rl import SandboxEnv'
```

## Connect to a controller

[Set up a Linux controller](https://boxmyagent.com/docs/self-host/) or use one your team operates. Configure `BOXMYAGENT_URL` with the service origin and supply `BOXMYAGENT_API_KEY` through your secret manager. Use HTTPS for remote connections. The SDK accepts HTTP on loopback for local development.

```python
from boxmyagent import Client

client = Client()
health = client.request("GET", "/health")
print(health["ok"])
```

The health check uses the SDK directly. To send a local checkout or download artifacts, [install the BoxMyAgent CLI](https://boxmyagent.com/docs/install/) separately and put it on your PATH. The CLI handles file selection, upload recovery and download verification.

## Recover a report

Run the following from the root of a [BoxMyAgent source checkout](https://github.com/mvplab-ai/boxmyagent) with a configured client and Python 3 available in the guest. The cart fixture deliberately fails one test. Its XML report should still be available after the workspace is removed.

```python
from boxmyagent import Client

client = Client()
run = client.runs.submit(
    source="examples/first-run",
    argv=["python3", "-B", "run_tests.py"],
    collect=["reports/tests.xml"],
)
print(run.id, flush=True)
result = client.runs.get(run.id).wait(timeout=90)
print(result.exit_code, result.artifact_status, result.cleanup_status)
if result.artifact_status == "saved":
    run.artifacts.download("results-" + run.id)
```

Save the run ID. If the wait times out, use `client.runs.get(run_id)` to check the original run before retrying. For the complete exercise, [compare two proposed fixes](https://boxmyagent.com/docs/compare-runs/).

## More examples

- [Python SDK guide](https://boxmyagent.com/docs/sdk/)
- [Reinforcement learning with SandboxEnv](https://boxmyagent.com/docs/rl/)
- [Recover after a disconnect](https://boxmyagent.com/docs/troubleshooting/)
- [Contribute to BoxMyAgent](https://boxmyagent.com/docs/roadmap/)

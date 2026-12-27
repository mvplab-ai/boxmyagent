# Reinforcement learning in disposable sandboxes

The [Python extension](../sdk/python/boxmyagent_rl.py) works with the single-host and fleet v1 APIs. A policy runs on the trainer. A different offline workspace runs each episode. Only source bytes, actions and JSON observations, rewards and metadata cross the boundary. The SDK never imports the environment or deserializes executable state on the trainer.

## Run the example

Choose an empty disposable project. Set `BOXMYAGENT_URL` to the authenticated controller endpoint and provide `BOXMYAGENT_API_KEY` through the operator environment. Use HTTPS outside loopback. The single-host key needs read, create, upload, files, export, exec and destroy. The fleet accepts a project runner. Choose an image with Python 3 and enough capacity for two workspaces. The example uses one CPU, 512 MiB of memory and 1 GiB of disk per workspace.

From the core checkout, run the following with Python 3.10 or newer.

```sh
umask 077
python3 -I -B examples/rl/train.py --workers 2 --trajectory evaluation.json
```

For the disposable Linux development service, start `make local` and run the command from the core checkout inside that shell. On a single-slot machine choose `--workers 1`. Specify the exact `--disk-mb` for a gVisor host with fixed slots.

The [trainer](../examples/rl/train.py) samples both actions in two contexts, learns a table of rewards, evaluates on a new seed, verifies the trajectory in another new workspace, and forces truncation at one step. It requires a return of 2 and an empty project after five allocations. The trajectory path must be new. Treat trajectories as private data because observations, actions and info come from the workload.

## Write an environment

Supply one UTF-8 Python file. The [bandit](../examples/rl/bandit.py) is a runnable example. Implement these two functions in the guest.

```python
def reset(seed):
    position = seed % 2
    return position, {"position": position}, {}

def step(state, action):
    if action not in (-1, 1):
        raise ValueError("choose left or right")
    position = state + action
    finished = abs(position) >= 3
    return position, {"position": position}, float(position == 3), finished, False, {}
```

The first value of both functions is the next private state. The guest stores this JSON value in its workspace. A new Python process runs each transition, so put all state needed by the next call in the returned state or in workspace files. For stochastic environments, seed the generator and persist the state required to reproduce the next draw. Avoid relying on process globals, wall clocks or unordered iteration. Use an approved custom image for extra libraries. Reserve `environment.py`, `request.json`, `state.json`, `response.json` and their `.tmp` names for the SDK.

The remaining reset values are the initial observation and an info object. The remaining step values are the observation, a finite numeric reward, two booleans for task termination and external truncation, and an info object. Use JSON strings for keys. The trainer gets the same values except for the private state. The API follows the reset and step conventions without requiring Gymnasium.

## Run a policy and verify its trajectory

Set `PYTHONPATH="$PWD/sdk/python"`. Save the environment above in `position.py` and run the following on the trainer.

```python
from pathlib import Path
from boxmyagent import Client
from boxmyagent_rl import SandboxEnv, rollouts

client = Client()
source = Path("position.py").read_bytes()
with SandboxEnv(client, source, max_steps=8) as env:
    obs, info = env.reset(seed=7)
    while True:
        obs, reward, terminated, truncated, info = env.step(1)
        if terminated or truncated:
            break
    trajectory = env.trajectory
    env.replay(trajectory)

episodes = rollouts(client, source, lambda obs, info, index: 1,
                    seeds=[7, 8, 9], workers=2, max_steps=8)
```

`rollouts` uses one sandbox per seed, returns results in input order and starts at most `workers` concurrent episodes. The policy receives the observation, info and zero-based step index. Use a thread-safe policy. There can be 1–32 workers and 1–256 seeds per call. Keep both within the project's actual capacity. Each trace records the source digest, resolved image, backend, GPU count, seed, step limit and acknowledged transitions. Replay requires the original source and a matching environment. It compares the initial result and each transition and closes the verification workspace on success or divergence.

## Limits and recovery

- `max_steps` defaults to 100 and is bounded by 10,000. A nonterminal transition at the limit sets `truncated=True`. A new episode requires reset. The step limit complements the 15-second command timeout and 600-second sandbox lifetime defaults. The maximum command timeout is 60 seconds. Project and provider limits also apply.
- Source and guest state are each bounded by 1 MiB. Action and response envelopes each have a 64 KiB limit. An episode permits 8 MiB of combined request and result envelopes. Keep each rollout small enough to retain in trainer memory.
- Optional `cpu`, `memory_mb`, `disk_mb`, `image` and `gpu_count` configure a new sandbox. Omit GPU allocation for CPU work. GPUs require a qualified host, exclusive capacity and GPU authority for every active episode.
- The SDK binds every write, command, read and deletion to the original generation. It checks offline mode before uploading code and pins the policy version when dispatching commands. Each response must match a fresh nonce. A lost reply, changed generation or invalid result ends the episode. The SDK never automatically reissues an action. Check the original command and workspace before choosing another episode.
- Use a context manager or call `close()`. It requests cancellation of pending work and waits for confirmed deletion. If cleanup raises, check `env.sandbox_id` and the operator's audit trail. A lost creation response can leave an empty workspace named `rl-` followed by the original request key. The sandbox has a bounded lifetime even if the trainer exits. Never delete a newer generation based on a stale trial.
- Run only trusted fixtures on the development namespace backend. Choose a separately qualified runtime for untrusted workloads. The environment controls its observations and rewards. Use an independent evaluator if reward integrity matters.

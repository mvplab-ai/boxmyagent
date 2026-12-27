# Build and replay a custom RL environment

Run a three-day inventory simulation, save its actions and rewards, and replay them in a fresh sandbox. Then change one saved reward to check that replay identifies the first difference.

## Separate the trainer from the environment

The trainer chooses how many units to order each day. The guest owns the inventory and the future demand schedule. The trainer sees stock on hand and learns each day's demand only after placing an order.

Use the controller and Python setup from [parallel rollouts](rl.md). This exercise needs one CPU sandbox at a time. From the core checkout, prepare a private directory for the example files.

```sh
umask 077
export PYTHONPATH="$PWD/sdk/python"
work=$(mktemp -d)
cd "$work"
```

Keep `BOXMYAGENT_URL` and `BOXMYAGENT_API_KEY` in the trainer's environment. The SDK uploads the single source file supplied to `SandboxEnv`. Any additional packages must already be present in the approved guest image.

## Write the guest

Save this as `inventory.py`. Each unit sold earns two points. Each unit ordered costs one point, each missed sale costs two, and each unit left in stock costs one.

```python
from random import Random


def reset(seed):
    rng = Random(seed)
    orders = [rng.randint(1, 3) for _ in range(3)]
    state = {"orders": orders, "stock": 1, "day": 0}
    return state, {"stock": 1}, {"days_left": 3}


def step(state, action):
    if type(action) is not int or not 0 <= action <= 3:
        raise ValueError("Order between zero and three units")
    demand = state["orders"][state["day"]]
    available = state["stock"] + action
    sold = min(available, demand)
    missed = demand - sold
    state["stock"] = available - sold
    state["day"] += 1
    reward = 2 * sold - action - 2 * missed - state["stock"]
    left = len(state["orders"]) - state["day"]
    observation = {"stock": state["stock"]}
    info = {"days_left": left, "demand": demand, "sold": sold}
    return state, observation, reward, left == 0, False, info
```

Each transition starts a new Python process. Generating the schedule once in `reset` and saving it in the returned state keeps the episode reproducible across process exits. A module-level random generator would lose its position on each call.

| Function | Values returned by the guest | Values received by the trainer |
| --- | --- | --- |
| `reset(seed)` | State, observation, info | Observation, info |
| `step(state, action)` | State, observation, reward, terminated, truncated, info | Observation, reward, terminated, truncated, info |

Use JSON-compatible values, string keys, a finite numeric reward, boolean flags and an object for `info`. The SDK saves state in the workspace. It reserves `environment.py`, `request.json`, `state.json`, `response.json` and their `.tmp` names. Anyone with permission to read workspace files may be able to inspect the state.

## Record a complete episode

Save this as `record.py`. The policy orders just enough to reach two units before each day's sales. The loop checks both ending flags before accepting the trajectory.

```python
import json
from pathlib import Path

from boxmyagent import Client
from boxmyagent_rl import SandboxEnv

client = Client()
source = Path("inventory.py").read_bytes()
with SandboxEnv(client, source, max_steps=3, lifetime=240) as env:
    obs, info = env.reset(seed=7)
    total = 0
    while True:
        action = max(0, 2 - obs["stock"])
        obs, reward, terminated, truncated, info = env.step(action)
        total += reward
        print(action, info["demand"], reward, obs["stock"])
        if terminated or truncated:
            break
    if not terminated or truncated or info["days_left"] != 0:
        raise RuntimeError("The episode ended before the third day")
    trace = env.trajectory

with Path("inventory.json").open("x", encoding="utf-8") as out:
    json.dump(trace, out, allow_nan=False, indent=2)
print("Return", total)
```

Run `python3 -B record.py`. For seed 7, the expected daily results are shown below. The return is 5.

| Day | Units ordered | Demand | Reward | Closing stock |
| --- | --- | --- | --- | --- |
| 1 | 1 | 2 | 3 | 0 |
| 2 | 2 | 1 | -1 | 1 |
| 3 | 1 | 2 | 3 | 0 |

The context manager confirms deletion before the example saves the trajectory. The file contains the seed, environment digest, resolved image, backend, GPU count, step limit, initial observation and info, and every acknowledged action and result. Keep the original source alongside the trace. Opening the output with `"x"` prevents an accidental overwrite.

![The recorded actions are 1, 2 and 1. Rewards 3, minus 1 and 3 sum to 5. A fresh replay matches the original rewards. Changing the expected first reward to 4 makes the comparison stop at the very first step.](figures/replay-check.svg)
Replay uses a fresh workspace with the original seed and actions. A mismatch at step 1 ends the comparison there.

## Replay and test for divergence

Save this as `verify.py`. Replay resets a new workspace with the saved seed and applies the recorded actions in order. The second pass deliberately changes an expected reward in memory. The file stays intact.

```python
import json
from copy import deepcopy
from pathlib import Path

from boxmyagent import Client
from boxmyagent_rl import SandboxEnv

trace = json.loads(Path("inventory.json").read_text(encoding="utf-8"))
source = Path("inventory.py").read_bytes()
client = Client()
with SandboxEnv(client, source, max_steps=3, lifetime=240) as env:
    verified = env.replay(trace)
    print("Verified", len(verified["steps"]), "steps")
    changed = deepcopy(trace)
    changed["steps"][0]["reward"] += 1
    try:
        env.replay(changed)
    except ValueError as error:
        if str(error) != "replay diverged at step 1":
            raise
        print(error)
    else:
        raise RuntimeError("Changed reward was accepted")

with SandboxEnv(client, source, max_steps=2, lifetime=240) as short:
    obs, _ = short.reset(seed=7)
    for _ in range(2):
        obs, _, terminated, truncated, info = short.step(max(0, 2 - obs["stock"]))
    if terminated or not truncated or info["days_left"] != 1:
        raise RuntimeError("Expected truncation with one day remaining")
    print("Truncated with one day remaining")
```

Run `python3 -B verify.py`. Expect three verified steps, a divergence at step 1, and truncation with one day remaining. Replay closes its workspace after verification or divergence. The shorter episode needs a new reset because its step limit differs from the saved trace.

## Diagnose a failed replay

- **Incompatible trajectory.** Check the exact source bytes, trace version and `max_steps`. Even an edit to a comment changes the source digest.
- **Divergence at reset.** Compare the resolved image, backend, GPU count and initial observation and info. Use the original approved image and Python version when regenerating seeded data.
- **Divergence at a step.** Compare that step's action, reward, observation, flags and info. Keep timestamps, random IDs and unordered collections out of results that must match exactly.
- **Transfer limit.** Allow up to 1 MiB each for source and the serialized state envelope. Each request or response envelope can use up to 64 KiB. The combined episode budget for these envelopes is 8 MiB, including reset. Leave space for protocol fields.
- **Uncertain command or cleanup.** Stop that episode. Record the command ID or request key and `env.sandbox_id` if available. Inspect the [original operation](troubleshooting.md) before starting new work. Never send an uncertain action again to the same workspace.

Replay checks the recorded transitions. It cannot establish that a third-party reward function is honest, or that a partial trace reached a terminal state. For untrusted tasks, keep scoring independent and review the [security guidance](security.md).

# Build a reinforcement learning environment

Give a policy two possible moves and a target distance. Run it in an offline sandbox, inspect the rewards and distinguish a missed target from a step budget that ran out.

## Define the task

A delivery starts two or three squares from its destination. The agent can walk one square or jump two. An exact arrival earns 5 points. Overshooting ends the episode with a reward of −5. Each intermediate move costs 1 point.

Use the [quickstart](quickstart.md) with one available CPU sandbox, a Python 3 image and permission to read, create, upload, access files, execute, export and destroy. Use a trusted fixture with the development backend. Start at the repository root with Python 3.10 or newer on the trainer.

```sh
umask 077
export PYTHONPATH="$PWD/sdk/python"
task=$(mktemp -d "${TMPDIR:-/tmp}/task.XXXXXXXX")
cd "$task"
```

Keep `BOXMYAGENT_URL` and `BOXMYAGENT_API_KEY` in the trainer's environment. The SDK transfers the environment source to the sandbox. Keep credentials out of the source, observations and actions.

## Write the guest code

Save this as `delivery.py` in the temporary directory. Each reset uses a seed to pick a starting distance. The trainer sees the remaining distance. Only the environment needs the move count between steps.

```python
def reset(seed):
    distance = 2 + seed % 2
    state = {"remaining": distance, "moves": 0}
    return state, distance, {}


def step(state, action):
    if action not in ("walk", "jump"):
        raise ValueError("Expected walk or jump")
    state["remaining"] -= 1 if action == "walk" else 2
    state["moves"] += 1
    left = state["remaining"]
    terminated = left <= 0
    reward = 5 if left == 0 else -5 if left < 0 else -1
    info = {"moves": state["moves"], "delivered": left == 0}
    return state, left, reward, terminated, False, info
```

The guest returns its next private state first. The SDK saves it in the sandbox and gives the trainer only the remaining fields. Each call runs a separate Python process, so a module variable would forget the previous move. Use JSON-compatible state, actions and observations, finite numeric rewards, boolean flags and an object for `info`.

## Run two policies under two budgets

Save this as `evaluate.py` beside `delivery.py`. A fresh sandbox runs each of the three trials. The trainer reads the environment as bytes and never imports it.

```python
from pathlib import Path
from boxmyagent import Client
from boxmyagent_rl import SandboxEnv

client = Client()
source = Path("delivery.py").read_bytes()

def evaluate(policy, budget):
    with SandboxEnv(client, source, max_steps=budget,
                    timeout=10, lifetime=120) as env:
        distance, _ = env.reset(seed=7)
        total = 0
        while True:
            action = policy(distance)
            distance, reward, done, truncated, info = env.step(action)
            total += reward
            if done or truncated:
                break
        moves = [step["action"] for step in env.trajectory["steps"]]
        print(moves, total, done, truncated, info["delivered"])
        return total, done, truncated, info["delivered"]

def careful(distance):
    return "jump" if distance >= 2 else "walk"

cases = [
    (lambda distance: "jump", 3, (-6, True, False, False)),
    (careful, 3, (4, True, False, True)),
    (careful, 1, (-1, False, True, False)),
]
for policy, budget, expected in cases:
    if evaluate(policy, budget) != expected:
        raise RuntimeError("Unexpected episode result")
```

```sh
python3 -B evaluate.py
```

## Score the three outcomes

All three episodes start three squares away. The first jump costs one point and leaves a single square.

| Actions | Return | Terminated | Truncated | Delivered |
| --- | --- | --- | --- | --- |
| Jump, jump | −6 | True | False | False |
| Jump, walk | 4 | True | False | True |
| Jump | −1 | False | True | False |

**Termination can mean failure.** The first policy overshoots, so the task ends without a delivery. The third episode still has a legal move when the trainer's budget expires. The SDK sets `truncated=True` and refuses further steps until reset. Use `info["delivered"]` to count successful deliveries.

## Keep the trainer honest

- **Action budget.** `max_steps` limits the number of actions. The ten-second timeout in this example applies to each guest command, including reset. The lifetime of 120 seconds covers the whole sandbox.
- **Invalid actions.** A spelling error such as `Jump` raises an error in the guest. The trainer should stop that episode and inspect the command. A missing reply is an uncertain transition. Do not score it as a normal loss or resend it to the same workspace.
- **Cleanup.** Each context manager waits for deletion when the block ends. If cleanup fails, inspect the reported sandbox ID and [recovery guidance](troubleshooting.md). After success, `boxmyagent list` should show no new active sandboxes.

Return to the checkout root and remove the temporary directory once you have saved your example. Continue with [parallel training](rl.md) or [trajectory replay](rl-replay.md). Follow the [quickstart](quickstart.md) to stop a disposable controller when you are done.

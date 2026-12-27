# Run parallel reinforcement learning rollouts

Learn a two-action policy in two offline sandboxes, then evaluate it on fresh seeds. The example has a known answer. A correct policy earns 2 points in two rounds.

## Prepare an empty project

Start from the core checkout with Python 3.10 or newer on the trainer and Python 3 in the guest image. The trainer runs your policy. Each episode gets a fresh sandbox that executes the environment. The Python SDK uses the standard library.

Follow the [quickstart](quickstart.md) to start a controller. For a running service, set `BOXMYAGENT_URL` and supply `BOXMYAGENT_API_KEY` through your existing secret manager. Use HTTPS outside loopback. A single-host key needs `read`, `create`, `upload`, `files`, `export`, `exec` and `destroy`. A fleet project runner can perform the CPU exercise.

If you use `make local`, save the checkout path in an exported variable before opening the disposable shell.

```sh
export BOXMYAGENT_ROOT="$PWD"
make local
```

The shell opens in a sample project. Run `cd "$BOXMYAGENT_ROOT"` inside it before continuing. Use trusted fixtures with this development backend. Review [runtime isolation](security.md) before accepting third-party environment code.

![Two sandboxes explore actions zero and one in order. Seed zero yields rewards minus one and minus one. Seed one yields plus one and plus one. The learned rule chooses the opposite action to the observed context and earns two points on seed 42.](figures/parallel-rollouts.svg)
Every context and action pairing appears once in training. Keep the learned policy fixed for the held-out evaluation.

## Train and save the first trajectory

From the checkout root, use a new private directory for the evaluation file. The example refuses to start if the project already has active workspaces.

```sh
umask 077
results=$(mktemp -d)
python3 -I -B examples/rl/train.py --workers 2 --trajectory "$results/evaluation.json"
python3 -m json.tool "$results/evaluation.json"
```

The two actions are numbered 0 and 1. The environment shows a context of 0 or 1, then flips it for the second round. Choosing the opposite number earns 1 point. Choosing the same number loses 1 point.

The trainer explores both actions, learns the policy `[1, 0]`, and tests it on seed 42. The run also replays that evaluation and checks a one-step time limit. Expect a `PASS RL` line with return `2` and five cleanups. Only the first two episodes need to run at the same time.

## Launch the rollouts yourself

This example uses the same environment with a separate evaluation batch. Run the following in your shell before starting Python. The standalone trainer above sets its own import path. Your script needs the SDK on its module path.

```sh
export PYTHONPATH="$PWD/sdk/python"
```

Run this complete Python example from the checkout root. The policy receives the current observation, the info object and a zero-based step index. Only the trainer reads the reward table.

```python
from pathlib import Path

from boxmyagent import Client
from boxmyagent_rl import rollouts

client = Client()
source = Path("examples/rl/bandit.py").read_bytes()
limits = dict(workers=2, max_steps=3, timeout=15, lifetime=240)


def explore(observation, info, index):
    return index


training = rollouts(client, source, explore, seeds=[0, 1], **limits)
values = {0: {}, 1: {}}
for episode in training:
    context, _ = episode["initial"]
    for step in episode["steps"]:
        values[context][step["action"]] = step["reward"]
        context = step["observation"]

if any(len(row) != 2 for row in values.values()):
    raise RuntimeError("Missing a context and action pair")
policy = [max(row, key=row.get) for row in values.values()]


def evaluate(observation, info, index):
    return policy[observation]


episodes = rollouts(client, source, evaluate, seeds=[43, 42], **limits)
scores = [(e["seed"], sum(s["reward"] for s in e["steps"])) for e in episodes]
if policy != [1, 0] or scores != [(43, 2), (42, 2)]:
    raise RuntimeError("Unexpected evaluation result")
print(policy, scores)
```

Each pair occurs exactly once during exploration, so a single reward fills each table entry. With noisy rewards, collect more samples and estimate a mean for each pair. Keep the policy fixed during evaluation. The SDK calls it from worker threads and returns episodes in seed order, even if seed 42 finishes first.

## Size a batch

| Setting | Effect |
| --- | --- |
| `workers` | Maximum simultaneous episodes per call. The default is 1 and the range is 1–32. |
| `seeds` | One episode per seed, 1–256 per call. Use integers from 0 through 2⁶³ − 1. |
| `cpu`, `memory_mb`, `disk_mb` | Each active episode requests 1 CPU, 512 MiB of memory and 1,024 MiB of disk by default. |
| `timeout` | Limit for each guest command, including reset. The default is 15 seconds and the maximum is 60. |
| `lifetime` | Sandbox lifetime in seconds, including time spent waiting on the trainer. The default is 600. Project limits can be lower. |
| `max_steps` | Maximum actions per episode. The default is 100 and the maximum is 10,000. |

Two workers at the defaults request two CPU slots, 1 GiB of memory and 2 GiB of disk in total. On a single-slot host, set `--workers 1` in the trainer or `workers=1` in Python. If the host uses fixed workspace slots, match the slot size with `--disk-mb` or `disk_mb`. For GPU workloads, each active environment needs its own authorized allocation. Omit `gpu_count` for CPU work.

## Check completion and cleanup

An environment can finish its task with `terminated=True` or end early with `truncated=True`. At the step limit, the SDK marks an unfinished task as truncated. Record both flags when calculating success rates. A failed command or lost reply raises an exception and provides no new transition to score.

`rollouts` closes each environment when its policy finishes or raises. If a batch raises, other workers may already have completed work. Check `boxmyagent list` and the original request records before submitting another batch. The [troubleshooting guide](troubleshooting.md) covers interrupted operations and cleanup.

Next, [write a custom environment and verify its replay](rl-replay.md). For lower-level command and file access, see the [SDK guide](sdk.md).

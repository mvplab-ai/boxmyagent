# Replay a reinforcement learning evaluation

[Developer wiki](Home.md) · [Python environment API](../docs/rl.md)

Use a two-action game to check that separate episodes produce a result you can reproduce. A trainer makes decisions on the client. Each guest runs the environment in its own offline workspace.

## Run the example

Use a disposable, empty project with a Python 3 guest, Python 3.10 or later on the client and the credentials described in the [RL tutorial](../website/pages/rl.md). Run from the checkout root. Choose two workers when the project has two free slots. On a single-slot machine use `--workers 1`. A fixed-size gVisor slot requires the matching `--disk-mb` value.

```sh
umask 077
results=$(mktemp -d)
python3 -I -B examples/rl/train.py --workers 2 --trajectory "$results/evaluation.json"
python3 -m json.tool "$results/evaluation.json"
```

The [trainer](../examples/rl/train.py) explores both actions for each context, evaluates the learned policy on seed 42 and replays the evaluation in a fresh sandbox. It also checks a time limit and verifies that the project has no active workspaces left.

## Read the result

| Check | Expected observation |
| --- | --- |
| Policy | `[1, 0]` chooses the opposite action for each context. |
| Return | Two correct decisions earn 2 points. |
| Replay | The recorded trajectory matches a new execution with the same inputs. |
| Time limit | A one-step cap truncates the episode before natural termination. |
| Cleanup | Five temporary episodes finish with no active sandboxes. |

Keep the trajectory private. Observations and environment metadata can contain sensitive inputs. A trajectory records a sequence of decisions. It does not save process memory.

## Adapt the test

Preserve the seed, environment source, action sequence, image and resource limits. The guest starts a new Python process for each transition, so put state that must survive in the environment's returned JSON or workspace files. A wall clock or an unseeded random source can make the same action sequence diverge.

If a transition lacks a confirmed result, retain its command ID. Inspect the [original outcome](recover-a-run.md) before retraining or evaluating another policy. Use the [replay guide](../website/pages/rl-replay.md) to investigate the first mismatch.

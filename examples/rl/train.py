"""Train a tabular policy, evaluate on a held-out seed and replay in a fresh sandbox."""

import argparse
import json
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parents[1] / "sdk/python"))
from boxmyagent import Client
from boxmyagent_rl import SandboxEnv, rollouts


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--workers", type=int, default=2)
    parser.add_argument("--disk-mb", type=int, default=1024)
    parser.add_argument("--trajectory", type=Path, help="write the evaluation episode to a new file")
    args = parser.parse_args()
    client = Client()
    source = (HERE / "bandit.py").read_bytes()
    resources = {"disk_mb": args.disk_mb, "lifetime": 240}
    before = {box.id for box in client.request("GET", "/sandboxes")["items"]}
    require(not before, "use an empty, disposable project")
    training = rollouts(
        client, source, lambda obs, info, index: index, [0, 1], workers=args.workers, max_steps=3, **resources
    )
    require([e["seed"] for e in training] == [0, 1], "seed order changed")
    # Both actions are sampled exactly once per context. The immediate
    # deterministic reward is the sample-mean value for that pair.
    q: list[dict[int, int]] = [{}, {}]
    for episode in training:
        observation, _ = episode["initial"]
        for step in episode["steps"]:
            q[observation][step["action"]] = step["reward"]
            observation = step["observation"]
    require(all(len(row) == 2 for row in q), "incomplete exploration")
    policy = [max(row, key=row.__getitem__) for row in q]
    with SandboxEnv(client, source, max_steps=3, **resources) as env:
        obs, _ = env.reset(seed=42)
        first = env.sandbox_id
        total = 0
        for _ in range(2):
            obs, reward, done, truncated, _ = env.step(policy[obs])
            total += reward
        require(done and not truncated and total == 2, "learned policy failed")
        trajectory = env.trajectory
        require(env.replay(trajectory) == trajectory, "replay mismatch")
    with SandboxEnv(client, source, max_steps=1, **resources) as env:
        env.reset(seed=42)
        require(env.sandbox_id != first, "sandbox was reused")
        _, _, done, truncated, _ = env.step(0)
        require(truncated and not done, "time limit was ignored")
    require(not client.request("GET", "/sandboxes")["items"], "unconfirmed cleanup")
    if args.trajectory:
        with args.trajectory.open("x", encoding="utf-8") as out:
            json.dump(trajectory, out, allow_nan=False, indent=2)
            out.write("\n")
    print(
        f"PASS RL {trajectory['backend']}, learned policy {policy}, return {total}, "
        f"workers {args.workers}, deterministic replay, truncation, five cleanups",
        flush=True,
    )


if __name__ == "__main__":
    main()

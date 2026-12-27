"""A two-round contextual bandit. This module runs inside the guest."""

import os
from pathlib import Path


def reset(seed):
    if os.geteuid() == 0 or "BOXMYAGENT_API_KEY" in os.environ:
        raise RuntimeError("expected unprivileged execution without service credentials")
    # This must succeed once in each fresh episode, even on a repeated seed.
    with Path("episode.marker").open("x") as f:
        f.write(str(seed))
    context = seed % 2
    return {"seed": seed, "round": 0}, context, {}


def step(state, action):
    if type(action) is not int or action not in (0, 1):
        raise ValueError("expected arm 0 or 1")
    if Path("episode.marker").read_text() != str(state["seed"]):
        raise RuntimeError("workspace changed")
    context = (state["seed"] + state["round"]) % 2
    reward = 1 if action != context else -1
    state["round"] += 1
    return state, 1 - context, reward, state["round"] == 2, False, {}

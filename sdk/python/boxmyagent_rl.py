"""Offline reinforcement-learning episodes using the standard boxmyagent v1 client."""

from __future__ import annotations

import hashlib
import json
import math
import threading
import time
import uuid
from concurrent.futures import ThreadPoolExecutor
from copy import deepcopy
from itertools import islice
from typing import Any

from boxmyagent import APIError, Client, Command, Operation, _id

# This program only runs in the remote guest. The trainer never imports the
# environment, reads its state, unpickles objects or interprets remote code.
_GUEST = r"""
import hashlib, json, os, runpy

def read(name):
    with open(name, "rb") as f:
        return f.read()

def save(name, value, limit):
    data = json.dumps(value, allow_nan=False, separators=(",", ":")).encode()
    if len(data) > limit:
        raise ValueError("RL result exceeds limit")
    with open(name + ".tmp", "xb") as f:
        f.write(data)
    os.replace(name + ".tmp", name)

request = json.loads(read("request.json"))
source = "environment.py"
if hashlib.sha256(read(source)).hexdigest() != request["digest"]:
    raise ValueError("environment changed")
env = runpy.run_path(source)
index = request["index"]
if index == 0:
    state, obs, info = env["reset"](request["seed"])
    result = [obs, info]
else:
    previous = json.loads(read("state.json"))
    if previous["index"] != index - 1 or previous["episode"] != request["episode"]:
        raise ValueError("out of sequence")
    state, obs, reward, terminated, truncated, info = env["step"](previous["state"], request["action"])
    result = [obs, reward, terminated, truncated, info]
save("state.json", {"episode": request["episode"], "index": index, "state": state}, 1 << 20)
save("response.json", {"nonce": request["nonce"], "result": result}, 1 << 16)
"""


def _bounded(value, name, maximum, minimum=1):
    if type(value) is not int or not minimum <= value <= maximum:
        raise ValueError(f"{name} must be an integer in {minimum}..{maximum}")
    return value


def _json(value):
    return json.dumps(value, allow_nan=False, separators=(",", ":"), sort_keys=True).encode()


def _validate_json(value):
    # Reject lossy conversions (tuples, non-string keys), NaN and infinities.
    data = _json(value)
    if len(data) > 65536 or json.loads(data) != value:
        raise ValueError("expected at most 64 KiB of JSON values")
    return data


def _result(raw, nonce, index):
    if len(raw) > 65536:
        raise ValueError("oversized RL transition")
    reply = json.loads(raw)
    if not isinstance(reply, dict) or reply.get("nonce") != nonce:
        raise ValueError("missing or stale RL transition")
    values = reply.get("result")
    if not isinstance(values, list) or len(values) != (5 if index else 2) or not isinstance(values[-1], dict):
        raise ValueError("invalid RL result or info")
    _validate_json(values)
    if index:
        _, reward, done, truncated, _ = values
        if (
            type(reward) not in (int, float)
            or not math.isfinite(reward)
            or type(done) is not bool
            or type(truncated) is not bool
        ):
            raise ValueError("invalid reward or termination flags")
    return values


class SandboxEnv:
    """One disposable offline sandbox per reset. Use as a context manager.

    Environment source defines reset(seed) -> (state, observation, info) and
    step(state, action) -> (state, observation, reward, terminated, truncated, info).
    All values are JSON. State stays inside the sandbox between commands.
    """

    def __init__(
        self,
        client: Client,
        source: str | bytes,
        *,
        max_steps=100,
        timeout=15,
        lifetime=600,
        cpu=1,
        memory_mb=512,
        disk_mb=1024,
        image=None,
        gpu_count=None,
    ):
        self.client = client
        self._source = source.encode() if isinstance(source, str) else source
        if not isinstance(self._source, bytes) or not 0 < len(self._source) <= 1 << 20:
            raise ValueError("expected Python source of 1 byte to 1 MiB")
        self._source.decode("utf-8")
        self._digest = hashlib.sha256(self._source).hexdigest()
        self._max_steps = _bounded(max_steps, "max_steps", 10000)
        self._timeout = _bounded(timeout, "timeout", 60)
        self._options = {
            "cpu": _bounded(cpu, "cpu", 1024),
            "memory_mb": _bounded(memory_mb, "memory_mb", 1 << 24, 64),
            "disk_mb": _bounded(disk_mb, "disk_mb", 1 << 24, 64),
            "policy": {"network": "none", "lifetime": _bounded(lifetime, "lifetime", 86400)},
        }
        if gpu_count is not None:
            self._options["gpu_count"] = _bounded(gpu_count, "gpu_count", 64)
        if image is not None:
            self._options["image"] = image
        self._lock = threading.RLock()
        self._box: str | None = None
        self._command: Command | None = None
        self._delete: Operation | None = None
        self._trace: dict[str, Any] | None = None
        self._delete_key: str | None = None
        self._ready = False

    @property
    def sandbox_id(self):
        return self._box

    @property
    def trajectory(self):
        """A detached, JSON-compatible record of acknowledged transitions."""
        with self._lock:
            return deepcopy(self._trace)

    def __enter__(self):
        return self

    def __exit__(self, *exc):
        self.close()

    def _request(self, method, suffix="", data=None, **kwargs):
        # Never resolve the latest generation before writing or deleting.
        if self._box is None:
            raise RuntimeError("missing RL sandbox")
        return self.client.request(method, "/sandboxes/" + self._box + suffix, data, generation=1, **kwargs)

    def close(self):
        """Cancel a pending command, then require a confirmed, generation-bound deletion."""
        with self._lock:
            self._ready = False
            if self._box is None:
                return
            if self._command is not None:
                self._command.signal()
                self._command.wait(self._timeout + 30)
                self._command = None
            if self._delete is None:
                # A lost submission response leaves no command ID to signal.
                # Wait for ownership to be released. Never resubmit an action.
                deadline = time.monotonic() + self._timeout + 30
                while True:
                    try:
                        reply = self._request("DELETE", request_key=self._delete_key)
                        break
                    except APIError as exc:
                        if exc.code != "workspace_busy" or time.monotonic() >= deadline:
                            raise
                        self._delete_key = uuid.uuid4().hex
                        time.sleep(0.25)
                self._delete = Operation(self.client, reply.operation_id)
            final = self._delete.wait(90)
            if final.state != "succeeded" or final.sandbox_id != self._box:
                raise RuntimeError(f"cleanup unconfirmed for {self._box}")
            self._box = self._delete = None

    def _exchange(self, index, **payload):
        nonce = uuid.uuid4().hex
        encoded = _validate_json(
            dict(payload, nonce=nonce, episode=self._episode, index=index, digest=self._digest)
        )
        self._request("PUT", "/files?path=request.json", encoded)
        command = self.client.exec(
            self._box,
            ["python3", "-I", "-B", "-c", _GUEST],
            wait=False,
            request_key=nonce,
            generation=1,
            policy_version=self._policy,
            timeout=self._timeout,
        )
        self._command = command
        result = command.wait(self._timeout + 45)
        command_id, self._command = command.id, None
        if (
            result.id != command_id
            or result.sandbox_id != self._box
            or result.generation != 1
            or result.state != "succeeded"
            or result.outcome != "exited"
            or result.exit_code != 0
        ):
            raise RuntimeError(f"RL transition unconfirmed for command {command_id}")
        raw = self._request("GET", "/files?path=response.json", binary=True)
        values = _result(raw, nonce, index)
        self._bytes += len(encoded) + len(raw)
        if self._bytes > 8 << 20:
            raise ValueError("episode exceeded 8 MiB transfer budget")
        return values

    def reset(self, seed=0):
        """Start a new generation-one sandbox and return (observation, info)."""
        _bounded(seed, "seed", (1 << 63) - 1, 0)
        with self._lock:
            self.close()
            self._trace = None
            self._bytes = 0
            self._episode = uuid.uuid4().hex
            self._delete_key = uuid.uuid4().hex
            reply = self.client.request(
                "POST",
                "/sandboxes",
                dict(self._options, name="rl-" + self._episode),
                request_key=self._episode,
            )
            self._box = _id(reply.id)
            try:
                op = Operation(self.client, reply.operation_id).wait(90)
                if op.state != "succeeded" or op.sandbox_id != self._box:
                    raise RuntimeError("sandbox creation unconfirmed")
                box = self._request("GET")
                if (
                    box.id != self._box
                    or box.generation != 1
                    or box.network != "none"
                    or box.state != "running"
                    or box.gpu_count != self._options.get("gpu_count", 0)
                ):
                    raise RuntimeError("unexpected RL sandbox identity, state, network or GPU count")
                self._policy = box.policy_version
                self._request("PUT", "/files?path=environment.py", self._source)
                obs, info = self._exchange(0, seed=seed)
                self._trace = {
                    "version": 1,
                    "environment_sha256": self._digest,
                    "seed": seed,
                    "max_steps": self._max_steps,
                    "image": box.image,
                    "backend": box.backend,
                    "gpu_count": box.gpu_count,
                    "initial": deepcopy([obs, info]),
                    "steps": [],
                }
                self._ready = True
                return obs, info
            except BaseException:
                self.close()
                raise

    def step(self, action):
        """Run one action and return (observation, reward, terminated, truncated, info)."""
        with self._lock:
            if not self._ready or self._trace is None:
                raise RuntimeError("reset the environment before stepping")
            index = len(self._trace["steps"]) + 1
            self._ready = False
            try:
                action = json.loads(_validate_json(action))
                obs, reward, done, truncated, info = self._exchange(index, action=action)
                truncated = truncated or (index >= self._max_steps and not done)
                self._trace["steps"].append(
                    {
                        "action": action,
                        "observation": deepcopy(obs),
                        "reward": reward,
                        "terminated": done,
                        "truncated": truncated,
                        "info": deepcopy(info),
                    }
                )
                self._ready = not (done or truncated)
                return obs, reward, done, truncated, info
            except BaseException:
                # An interrupted transition may already have advanced the
                # guest. Never dispatch again on this episode.
                self.close()
                raise

    def replay(self, trajectory):
        """Verify every recorded transition, in order, in a fresh sandbox."""
        with self._lock:
            if (
                trajectory["environment_sha256"] != self._digest
                or trajectory["version"] != 1
                or trajectory["max_steps"] != self._max_steps
                or len(trajectory["steps"]) > self._max_steps
            ):
                raise ValueError("incompatible RL trajectory")
            self.reset(trajectory["seed"])
            try:
                if self._trace is None or _json(self._trace) != _json(dict(trajectory, steps=[])):
                    raise ValueError("replay diverged at reset")
                for index, step in enumerate(trajectory["steps"], 1):
                    self.step(step["action"])
                    if _json(self._trace["steps"][-1]) != _json(step):
                        raise ValueError(f"replay diverged at step {index}")
                return self.trajectory
            finally:
                self.close()


def rollouts(client, source, policy, seeds, *, workers=1, **options):
    """Evaluate policy(observation, info, step_index) in seed order, with bounded concurrency."""
    _bounded(workers, "workers", 32)
    seeds = list(islice(seeds, 257))
    _bounded(len(seeds), "episode count", 256)
    for seed in seeds:
        _bounded(seed, "seed", (1 << 63) - 1, 0)

    def episode(seed):
        with SandboxEnv(client, source, **options) as env:
            obs, info = env.reset(seed)
            index = 0
            while True:
                obs, _, done, truncated, info = env.step(policy(obs, info, index))
                if done or truncated:
                    return env.trajectory
                index += 1

    with ThreadPoolExecutor(max_workers=workers) as pool:
        return list(pool.map(episode, seeds))

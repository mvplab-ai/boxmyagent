"""One bounded workspace, offline gVisor and a loopback HTTPS listener."""
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from preflight import config, engine, launch, pair, protected, require, volume


def arguments(etc, state):
    data = state / "data"
    master = protected(state / "master", private=True)
    require((state / "master").stat().st_size == 32 and data.resolve() == data, "invalid server state")
    protected(data / "controller.sqlite", private=True)
    tls = pair(etc, "tls")
    images = config(etc / "images.json")
    require(isinstance(images, dict) and set(images) == {"python-tests"}, "expected one python-tests image")
    volume(data / "boxes", data, 7168, 10240)
    engine(images["python-tests"])
    return ["serve", "--listen", "127.0.0.1:8787", *tls, "--backend", "gvisor",
            "--images", str(etc / "images.json"), "--data", str(data), "--master-key", master,
            "--max-boxes", "1", "--disk-mb", "10240"]


if __name__ == "__main__":
    launch("boxmyagentd", arguments, extra_groups=("docker",))

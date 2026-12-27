"""Disposable NVIDIA device check. Never creates a host qualification record."""
import json
import os
import pathlib
import shutil
import subprocess
import sys
import uuid
import ctypes as ct
import platform


def capabilities():
    paths = ["/dev/kvm", "/var/run/docker.sock", "/sys/fs/cgroup/cgroup.controllers",
             "/dev/nvidiactl", "/dev/nvidia-uvm", "/dev/nvidia-modeset"]
    info = {path: os.path.exists(path) for path in paths}
    info.update({name: bool(shutil.which(name)) for name in ("dockerd", "runsc", "nvidia-smi", "kubelet")})
    info.update(arch=platform.machine(), kernel=platform.release(), python=platform.python_version())
    if info["nvidia-smi"]:
        data = subprocess.check_output(["nvidia-smi", "--query-gpu=name,driver_version,memory.total",
                                        "--format=csv,noheader"], text=True, timeout=5)
        info["gpu"] = data.strip()
    print(json.dumps(info), flush=True)


def test(witness):
    if os.geteuid() == 0:
        os.setgroups([])
        os.setgid(65534)
        os.setuid(65534)
    if os.geteuid() == 0:
        raise RuntimeError("unprivileged compute required")
    lib = ct.CDLL("libcuda.so.1")
    def call(name,*args):
        rc = getattr(lib,name)(*args)
        if rc:
            raise RuntimeError(f"{name} returned {rc}")
    call("cuInit",0)
    count = ct.c_int()
    call("cuDeviceGetCount",ct.byref(count))
    if count.value != 1:
        raise RuntimeError("one dedicated GPU required")
    dev = ct.c_int()
    call("cuDeviceGet",ct.byref(dev),0)
    identity = (ct.c_ubyte * 16)()
    call("cuDeviceGetUuid",ct.byref(identity),dev)
    target = "GPU-"+str(uuid.UUID(bytes=bytes(identity)))
    name = ct.create_string_buffer(128)
    call("cuDeviceGetName",name,128,dev)
    print("Device:",name.value.decode(),"uid",os.geteuid(),flush=True)
    if shutil.which("nvidia-smi"):
        ident = subprocess.check_output(["nvidia-smi","--query-gpu=uuid","--format=csv,noheader"],
                                        text=True,timeout=5).strip()
        if ident != target:
            raise RuntimeError("inventory mismatch")
    scope = {"__name__":"gpu_probe"}
    exec(compile(witness,"cuda.py","exec"),scope)
    scope["compute"]([target])
    print("PASS direct hardware computation: all 128 CUDA outputs", flush=True)
    try:
        scope["compute"](["GPU-00000000-0000-0000-0000-000000000000"])
    except RuntimeError:
        print("PASS mismatched device rejected",flush=True)
    else:
        raise RuntimeError("wrong device accepted")
    try:
        scope["qualify"]([target])
    except RuntimeError:
        print("REJECT strict guest preflight. No GPU sandbox qualification.", flush=True)
        return 2
    print("PASS container witness only. No Docker or gVisor verification.", flush=True)
    return 0


if __name__ == "__main__":
    capabilities()
    witness = sys.argv[1] if len(sys.argv)>1 else (pathlib.Path(__file__).resolve().parents[2] /
                                                 "internal/gpu/cuda.py").read_text()
    sys.exit(test(witness))

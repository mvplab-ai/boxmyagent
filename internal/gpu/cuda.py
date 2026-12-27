"""Trusted offline preflight. The only arguments are the expected UUIDs."""
import ctypes as ct
import glob
import os
import re
import sys
import uuid


def require(value):
    if not value:
        raise RuntimeError("GPU isolation or computation failed")


def qualify(expected):
    require(os.geteuid() != 0)
    require(not os.path.exists("/var/run/docker.sock"))
    require(not glob.glob("/dev/dri/*"))
    require(not glob.glob("/dev/nvidia-modeset"))
    require(not glob.glob("/dev/nvidia-caps/*"))
    if not expected:
        require(not glob.glob("/dev/nvidia*"))
        return

    nodes = glob.glob("/dev/nvidia*")
    require(sum(bool(re.fullmatch(r"/dev/nvidia[0-9]+", name)) for name in nodes) == len(expected))
    require("/dev/nvidiactl" in nodes and "/dev/nvidia-uvm" in nodes)

    compute(expected)


def compute(expected):
    """Exercise hardware only. This function cannot issue an isolation proof."""
    require(os.geteuid() != 0 and len(expected) > 0)
    # Use the driver API. No compiler, CUDA SDK or Python packages are needed.
    driver = ct.CDLL("libcuda.so.1")

    def cuda(symbol, *args):
        require(getattr(driver, symbol)(*args) == 0)

    cuda("cuInit", 0)
    count = ct.c_int()
    cuda("cuDeviceGetCount", ct.byref(count))
    require(count.value == len(expected))
    seen = []
    for index in range(count.value):
        dev = ct.c_int()
        cuda("cuDeviceGet", ct.byref(dev), index)
        ident = (ct.c_ubyte * 16)()
        cuda("cuDeviceGetUuid", ct.byref(ident), dev)
        seen.append("GPU-" + str(uuid.UUID(bytes=bytes(ident))))
    require(sorted(seen) == sorted(expected))

    # A GPU ID or nvidia-smi result alone cannot attest working CUDA.
    # Each thread writes its own index plus 19 to a distinct 32-bit cell.
    ptx = b"""
.version 7.0
.target sm_75
.address_size 64
.visible .entry witness(.param .u64 result)
{
    .reg .u32 r, val;
    .reg .u64 p, off;
    ld.param.u64 p, [result];
    mov.u32 r, %tid.x;
    mad.wide.u32 off, r, 4, p;
    add.u32 val, r, 19;
    st.global.u32 [off], val;
    ret;
}
"""
    for index in range(count.value):
        dev = ct.c_int()
        cuda("cuDeviceGet", ct.byref(dev), index)
        ctx = ct.c_void_p()
        cuda("cuCtxCreate_v2", ct.byref(ctx), 0, dev)
        try:
            module = ct.c_void_p()
            kernel = ct.c_void_p()
            cuda("cuModuleLoadData", ct.byref(module), ct.c_char_p(ptx))
            cuda("cuModuleGetFunction", ct.byref(kernel), module, b"witness")
            ptr = ct.c_uint64()
            out = (ct.c_uint32 * 128)()
            size = ct.c_size_t(ct.sizeof(out))
            cuda("cuMemAlloc_v2", ct.byref(ptr), size)
            args = (ct.c_void_p * 1)(ct.addressof(ptr))
            cuda("cuLaunchKernel", kernel, 1, 1, 1, 128, 1, 1, 0, None, args, None)
            cuda("cuCtxSynchronize")
            cuda("cuMemcpyDtoH_v2", ct.byref(out), ptr, size)
            require(list(out) == list(range(19, 147)))
            cuda("cuMemFree_v2", ptr)
            cuda("cuModuleUnload", module)
        finally:
            cuda("cuCtxDestroy_v2", ctx)


if __name__ == "__main__":
    qualify(sys.argv[1:])
    print("boxmyagent-device-check-ok")

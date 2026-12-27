// Called by service.py after qualification, allocation and permission checks.
import { readFile } from 'node:fs/promises';
import { Client } from '../../sdk/typescript/boxmyagent.ts';

const target = process.argv[2];
if (!/^sb_[a-f0-9]{32}$/.test(target ?? '')) throw new Error('Invalid sandbox ID');
const witness = await readFile(new URL('../../internal/gpu/cuda.py', import.meta.url), 'utf8');
// The approved runtime separately verifies the assigned identity at boot.
// Keep the driver's identifier inside this workload, including on failure.
const code = `__name__ = "service_witness"
${witness}
driver = ct.CDLL("libcuda.so.1")
require(driver.cuInit(0) == 0)
dev = ct.c_int()
require(driver.cuDeviceGet(ct.byref(dev), 0) == 0)
identity = (ct.c_ubyte * 16)()
require(driver.cuDeviceGetUuid(ct.byref(identity), dev) == 0)
qualify(["GPU-" + str(uuid.UUID(bytes=bytes(identity)))])
print("boxmyagent-cuda-128-ok")
`;
const client = new Client();
const cmd = await client.exec(target, ['/usr/bin/python3', '-I', '-S', '-c', code],
                              {generation: 1, wait: false});
const result = await cmd.wait(80_000);
const {items} = await cmd.output();
const stdout = items.filter(e => e.type === 'output' && e.stream === 'stdout').map(e => e.data).join('');
if (result.state !== 'succeeded' || result.exit_code !== 0 || result.sandbox_id !== target ||
    result.generation !== 1 || stdout !== 'boxmyagent-cuda-128-ok\n' || items.at(-1)?.type !== 'exit' ||
    items.some(e => e.type === 'gap' || e.stream === 'stderr')) throw new Error('GPU service check failed');
console.log('verified');

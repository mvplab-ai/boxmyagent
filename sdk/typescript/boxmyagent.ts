/** Node client for boxmyagent /v1. All methods preserve server-side IDs and outcomes. */
import { execFile } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import { promisify } from 'node:util';
import { setTimeout as delay } from 'node:timers/promises';

type Fields = Record<string, unknown>;
export interface Result extends Fields {
  state: string;
  id?: string;
  run_id?: string;
  command_id?: string;
  sandbox_id?: string;
  generation?: number;
  outcome?: string | null;
  dispatch_state?: 'not_started' | 'dispatched' | 'uncertain' | null;
  retry_safe?: boolean;
  exit_code?: number | null;
  signal?: string | null;
  artifact_status?: string | null;
  reason?: string;
}
export interface Sandbox extends Result {
  id: string;
  generation: number;
  policy_version: number;
  network: string;
  gpu_count?: number;
}
export interface Submission {
  argv: string[];
  source?: string;
  sandbox_id?: string;
  image?: string;
  gpu_count?: number;
  timeout?: number;
  collect?: string[];
  keep?: boolean;
  exact?: boolean;
  delete?: boolean;
  requestKey?: string;
}
export interface Artifact {
  id: string;
  path: string;
  bytes: number;
  hash: string;
  expires_at: string;
}
export interface Output extends Fields {
  items: {seq: number; type: string; stream?: string; data?: string; reason?: string}[];
}
export type RecoveryPolicy = 'verify_first' | 'require_approval' | 'model_decides';
export type ResolutionDecision = 'present' | 'absent' | 'approve' | 'deny';
export interface AgentConfig {
  name: string;
  provider: 'openai' | 'anthropic';
  model: string;
  system: string;
  tools: ('sandbox_run' | 'sandbox_read_file' | 'sandbox_write_file' | 'sandbox_list_files')[];
  sandbox?: {image?: string};
}
export interface AgentVersion {
  id: string;
  version: number;
}
export interface SessionConfig {
  agent_id: string;
  message: string;
  version?: number;
  limits?: {max_steps?: number; timeout_s?: number; max_tokens?: number};
  recovery_policy?: RecoveryPolicy;
}
export interface SessionStatus extends Result {
  id: string;
  agent_id: string;
  version: number;
  state: 'running' | 'idle' | 'rescheduling' | 'terminated';
  recovery_policy: RecoveryPolicy;
  usage: {steps: number; tokens: number};
  limits: Required<NonNullable<SessionConfig['limits']>>;
  awaiting_operation?: string;
  next_seq: number;
}
export interface SessionEvent {
  seq: number;
  type: string;
  at: string;
  data: Fields;
}
export interface SessionReceipt {seq: number; state: SessionStatus['state']}
export interface SessionPage {
  items: SessionEvent[];
  next_seq: number;
  state: SessionStatus['state'];
}
interface Options {
  url?: string;
  apiKey?: string;
  cli?: string;
  timeoutMs?: number;
}
interface RequestOptions {
  generation?: number;
  requestKey?: string;
  timeoutMs?: number;
  binary?: boolean;
  waitForCompletion?: boolean;
}
interface ErrorBody extends Fields {
  error?: {code?: string; message?: string; request_id?: string};
  run_id?: string;
}

export class APIError extends Error {
  readonly detail: ErrorBody;
  readonly code: string;
  readonly requestKey?: string;
  readonly runId?: string;
  constructor(detail: ErrorBody, key?: string) {
    super(detail.error?.message ?? 'boxmyagent request failed');
    this.code = detail.error?.code ?? 'client_error';
    this.detail = detail;
    this.requestKey = key;
    this.runId = detail.run_id;
  }
}

function id(value: string) {
  if (typeof value !== 'string' || !/^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$/.test(value)) {
    throw new Error('invalid resource ID');
  }
  return value;
}

function integer(value: number, name: string, minimum = 1) {
  if (!Number.isSafeInteger(value) || value < minimum) throw new Error(name + ' must be an integer >= ' + minimum);
  return value;
}

const runCLI = promisify(execFile);
const finalStates = new Set(['succeeded', 'failed', 'cancelled', 'interrupted', 'timed_out', 'exited']);

export class Client {
  readonly #url: string;
  readonly #key: string;
  readonly #cli: string;
  readonly #timeout: number;
  readonly agents = {
    create: (config: AgentConfig, requestKey?: string) =>
      this.request<AgentVersion>('POST', '/agents', config, {requestKey}),
    get: (agentId: string, version?: number) => {
      const query = version === undefined ? '' : '?version=' + integer(version, 'version');
      return this.request<AgentVersion & AgentConfig>('GET', '/agents/' + id(agentId) + query);
    },
  };
  readonly sessions = {
    create: async (config: SessionConfig, requestKey: string = randomUUID()) => {
      id(config.agent_id);
      if (config.version !== undefined) integer(config.version, 'version');
      const result = await this.request<SessionStatus>('POST', '/sessions', config, {requestKey});
      return new Session(this, result.id, requestKey);
    },
    get: (sessionId: string) => new Session(this, sessionId),
  };
  readonly runs = {
    get: (runId: string) => new Run(this, runId),
    submit: async (input: Submission): Promise<Run> => {
      const key = input.requestKey ?? randomUUID();
      let reply: {run_id: string};
      if (!Array.isArray(input.argv) || !input.argv.length) throw new Error('expected an argv array');
      if (input.gpu_count !== undefined) {
        integer(input.gpu_count, 'gpu_count');
        if (input.sandbox_id !== undefined || input.source === undefined) {
          throw new Error('gpu_count requires a fresh sandbox and local checkout');
        }
      }
      if (input.source !== undefined) {
        if (!input.source) throw new Error('source must be an explicit path');
        const args = ['run', '--detach', '--request-key=' + key, '--source=' + input.source];
        if (input.sandbox_id) args.push('--id=' + input.sandbox_id);
        if (input.image) args.push('--image=' + input.image);
        if (input.gpu_count !== undefined) args.push('--gpu-count=' + input.gpu_count);
        if (input.timeout !== undefined) args.push('--timeout=' + input.timeout);
        for (const flag of ['keep', 'exact', 'delete'] as const) if (input[flag]) args.push('--' + flag);
        for (const path of input.collect ?? []) args.push('--collect=' + path);
        reply = await this.#local([...args, '--', ...input.argv], key);
      } else {
        if (!input.sandbox_id || input.exact || input.delete || input.image) {
          throw new Error('remote-only runs require a sandbox and no image or sync flags');
        }
        const box = await this.sandbox(input.sandbox_id);
        reply = await this.request('POST', '/runs', {
          sandbox_id: box.id, policy_version: box.policy_version, sync: false,
          argv: input.argv, collect: input.collect ?? [], keep: input.keep ?? false, timeout: input.timeout
        }, {generation: box.generation, requestKey: key});
      }
      return new Run(this, reply.run_id, key);
    }
  };

  constructor(options: Options = {}) {
    const url = new URL(options.url ?? process.env.BOXMYAGENT_URL ?? '');
    const loopback = ['127.0.0.1', 'localhost', '[::1]'].includes(url.hostname);
    if (url.username || url.password || url.search || url.hash ||
        (url.protocol !== 'https:' && !(loopback && url.protocol === 'http:'))) {
      throw new Error('expected HTTPS or loopback URL');
    }
    this.#url = url.href.replace(/\/+$/, '').replace(/\/v1$/, '');
    this.#key = options.apiKey ?? process.env.BOXMYAGENT_API_KEY ?? '';
    if (!this.#key) throw new Error('set BOXMYAGENT_API_KEY');
    this.#cli = options.cli ?? 'boxmyagent';
    this.#timeout = options.timeoutMs ?? 90_000;
  }

  async request<T = Fields>(method: string, path: string, body?: unknown, options: RequestOptions = {}): Promise<T> {
    if (!path.startsWith('/') || path.startsWith('//')) throw new Error('expected a path relative to /v1');
    const headers: Record<string, string> = {Authorization: 'Bearer ' + this.#key};
    if (options.waitForCompletion) {
      // Leave room for transport when the remaining timeout is short.
      const budget = Math.min(this.#timeout, options.timeoutMs ?? this.#timeout);
      headers['X-Boxmyagent-Wait-Ms'] = String(Math.max(0, Math.min(200, Math.floor(budget) - 20)));
    }
    if (method !== 'GET' && !path.endsWith('/stdin')) {
      headers['Idempotency-Key'] = options.requestKey ?? randomUUID();
    }
    if (options.generation !== undefined) headers['If-Match'] = '"' + options.generation + '"';
    const raw = body instanceof Uint8Array;
    if (body !== undefined) headers['Content-Type'] = raw ? 'application/octet-stream' : 'application/json';
    const key = headers['Idempotency-Key'];
    try {
      const r = await fetch(this.#url + '/v1' + path, {
        method, headers, redirect: 'manual', signal: AbortSignal.timeout(options.timeoutMs ?? this.#timeout),
        body: raw ? Buffer.from(body) : JSON.stringify(body),
      });
      const chunks: Uint8Array[] = [];
      let size = 0;
      if (r.body) {
        const reader = r.body.getReader();
        while (true) {
          const {value, done} = await reader.read();
          if (done) break;
          size += value.length;
          if (size > 80 << 20) {
            await reader.cancel();
            throw new Error('response exceeds 80 MiB');
          }
          chunks.push(value);
        }
      }
      const data = Buffer.concat(chunks);
      if (!r.ok) {
        let detail;
        try { detail = JSON.parse(data.toString()); } catch { /* non-JSON proxy error */ }
        throw new APIError(detail?.error ? detail : {error: {code: 'http_error', message: 'HTTP ' + r.status}}, key);
      }
      return options.binary ? data as T : (data.length ? JSON.parse(data.toString()) : {} as T);
    } catch (e) {
      if (e instanceof APIError) throw e;
      throw new APIError({error: {code: 'transport_error', message: 'Response unavailable. Check the original request.'}}, key);
    }
  }

  async #local<T>(args: string[], key?: string): Promise<T> {
    let text: string;
    try {
      const result = await runCLI(this.#cli, ['--json', ...args], {
        env: {...process.env, BOXMYAGENT_URL: this.#url, BOXMYAGENT_API_KEY: this.#key},
        timeout: this.#timeout, maxBuffer: 80 << 20, encoding: 'utf8',
      });
      text = result.stdout;
    } catch (e) {
      let detail;
      try { detail = JSON.parse((e as {stdout: string}).stdout); } catch { /* CLI failed before JSON */ }
      if (detail?.run_id && finalStates.has(detail?.state)) return detail;
      throw new APIError(detail ?? {error: {code: 'cli_error', message: 'Check boxmyagent installation and original request.'}}, key);
    }
    let reply;
    try { reply = JSON.parse(text); } catch { throw new APIError({error: {code: 'invalid_response'}}, key); }
    if (reply.error && !(reply.run_id && finalStates.has(reply.state))) throw new APIError(reply, key);
    return reply;
  }

  download(runId: string, directory: string) {
    return this.#local<{items: Artifact[]}>(['artifacts', id(runId), '--out=' + directory]);
  }
  sandbox(target: string) { return this.request<Sandbox>('GET', '/sandboxes/' + id(target)); }
  command(commandId: string) { return new Command(this, commandId); }

  async create(options: Fields & {gpu_count?: number} = {}, requestKey?: string) {
    if (options.gpu_count !== undefined) integer(options.gpu_count, 'gpu_count');
    const reply = await this.request<{operation_id: string}>('POST', '/sandboxes', options, {requestKey});
    return new Operation(this, reply.operation_id);
  }
  async lifecycle(target: string, action: 'stop'|'start'|'reset'|'suspend'|'resume'|'fork'|'snapshots'|'destroy', options: Fields = {}) {
    const box = await this.sandbox(target);
    const path = '/sandboxes/' + id(box.id);
    const reply = await this.request<{operation_id: string}>(
      action === 'destroy' ? 'DELETE' : 'POST', action === 'destroy' ? path : path + '/' + id(action),
      action === 'destroy' ? undefined : options, {generation: box.generation});
    return new Operation(this, reply.operation_id);
  }
  async exec(target: string, argv: string[], options: {wait: false; requestKey?: string; generation?: number} & Fields): Promise<Command>;
  async exec(target: string, argv: string[], options?: {wait?: true; requestKey?: string; generation?: number} & Fields): Promise<Result>;
  async exec(target: string, argv: string[], options: {wait?: boolean; requestKey?: string; generation?: number} & Fields = {}) {
    // Preserve the caller's URL across retries. The server resolves names atomically.
    const {wait = true, requestKey, generation, ...rest} = options;
    const reply = await this.request<{id: string}>('POST', '/sandboxes/' + id(target) + '/commands',
      {...rest, argv}, {generation, requestKey});
    const cmd = this.command(reply.id);
    return wait ? cmd.wait() : cmd;
  }

  async readFile(target: string, path: string) {
    const box = await this.sandbox(target);
    return this.request<Buffer>('GET', '/sandboxes/' + id(box.id) + '/files?' + new URLSearchParams({path}),
      undefined, {binary: true, generation: box.generation});
  }
  async writeFile(target: string, path: string, data: Uint8Array, expectedHash?: string) {
    const box = await this.sandbox(target);
    const q = new URLSearchParams({path});
    if (expectedHash !== undefined) q.set('expected_hash', expectedHash);
    return this.request('PUT', '/sandboxes/' + id(box.id) + '/files?' + q, data, {generation: box.generation});
  }
}

class Handle<T extends Result = Result> {
  protected readonly stopStates = finalStates;
  readonly id: string;
  protected readonly path: string;
  protected readonly client: Client;
  constructor(client: Client, kind: string, identifier: string) {
    this.id = id(identifier);
    this.path = '/' + kind + '/' + this.id;
    this.client = client;
  }
  status() { return this.client.request<T>('GET', this.path); }
  async wait(timeoutMs?: number): Promise<T> {
    const end = timeoutMs === undefined ? Infinity : performance.now() + timeoutMs;
    const waitForCompletion = this.path.startsWith('/runs/') || this.path.startsWith('/commands/');
    let interval = this.path.startsWith('/sessions/') ? 200 : 10;
    for (;;) {
      const start = performance.now();
      const left = end - start;
      if (left <= 0) throw new Error('wait expired, reattach to ' + this.id);
      const record = await this.client.request<T>('GET', this.path, undefined, {
        timeoutMs: left === Infinity ? undefined : Math.ceil(left), waitForCompletion,
      });
      if (this.stopStates.has(record.state)) return record;
      // Back off on old controllers, without sleeping twice after a long GET.
      const pause = Math.min(start + interval, end) - performance.now();
      if (pause > 0) await delay(Math.ceil(pause));
      interval = Math.min(interval * 2, 200);
    }
  }
}

export class Operation extends Handle {
  constructor(client: Client, operationId: string) { super(client, 'operations', operationId); }
}
export class Command extends Handle {
  constructor(client: Client, commandId: string) { super(client, 'commands', commandId); }
  output(afterSeq = 0) {
    return this.client.request<Output>('GET', this.path + '/output?after_seq=' + encodeURIComponent(afterSeq));
  }
  signal(signal: 'interrupt'|'terminate'|'kill' = 'terminate') {
    return this.client.request<Result>('POST', this.path + '/signal', {signal});
  }
}
export class Run extends Handle {
  readonly requestKey?: string;
  constructor(client: Client, runId: string, key?: string) {
    super(client, 'runs', runId);
    this.requestKey = key;
  }
  readonly artifacts = {
    list: async () => (await this.client.request<{items: Artifact[]}>('GET', this.path + '/artifacts')).items,
    download: (directory: string) => this.client.download(this.id, directory),
  };
  cancel() { return this.client.request('POST', this.path + '/cancel', {}); }
}

export class Session extends Handle<SessionStatus> {
  protected override readonly stopStates = new Set(['idle', 'terminated']);
  readonly requestKey?: string;
  constructor(client: Client, sessionId: string, requestKey?: string) {
    super(client, 'sessions', sessionId);
    this.requestKey = requestKey;
  }
  events(afterSeq = 0) {
    return this.client.request<SessionPage>('GET', this.path + '/events?after_seq=' + integer(afterSeq, 'afterSeq', 0));
  }
  async *follow(afterSeq = 0): AsyncGenerator<SessionEvent> {
    for (;;) {
      const page = await this.events(afterSeq);
      for (const event of page.items) {
        if (event.seq <= afterSeq) throw new Error('non-advancing event sequence');
        afterSeq = event.seq;
        yield event;
      }
      if (this.stopStates.has(page.state)) return;
      await delay(250);
    }
  }
  send(message: string, requestKey?: string) {
    return this.client.request<SessionReceipt>('POST', this.path + '/events', {message}, {requestKey});
  }
  interrupt(requestKey?: string) {
    return this.client.request<SessionReceipt>('POST', this.path + '/events', {interrupt: true}, {requestKey});
  }
  resolve(operationId: string, decision: ResolutionDecision, evidence: string, requestKey?: string, originalOperationId?: string) {
    const resolution = {operation_id: id(operationId), decision, evidence,
      ...(originalOperationId === undefined ? {} : {original_operation_id: id(originalOperationId)})};
    return this.client.request<SessionReceipt>('POST', this.path + '/events', {resolution}, {requestKey});
  }
  async terminate(requestKey?: string) {
    const res = await this.client.request<{operation_id: string}>('DELETE', this.path, undefined, {requestKey});
    return new Operation(this.client, res.operation_id);
  }
}

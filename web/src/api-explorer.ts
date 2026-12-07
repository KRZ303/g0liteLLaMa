import { resolveApiURL } from '@/lib/api/client';
import type { WorkspaceSnapshot } from '@/lib/workspace';

export const proxyMethods = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD', 'OPTIONS'] as const;
export const previewLimit = 64 * 1024;
export type Credentials = 'session' | 'key' | 'none';

type Security = Array<Record<string, string[]>>;
interface Parameter {
  name: string;
  in: 'path' | 'query' | 'header';
  required?: boolean;
  description?: string;
  schema?: { type?: string };
}
interface OperationSpec {
  summary?: string;
  description?: string;
  security?: Security;
  parameters?: Array<Parameter | { $ref: string }>;
  requestBody?: { required?: boolean; content?: Record<string, { example?: unknown }> };
  responses?: Record<string, { description?: string; $ref?: string }>;
  'x-desktop-only'?: boolean;
  'x-login-session-only'?: boolean;
  'x-trusted-peer-only'?: boolean;
  'x-websocket-example'?: unknown;
}
interface PathSpec extends OperationSpec {
  'x-any-method'?: boolean;
  'x-security'?: Security;
  get?: OperationSpec;
  post?: OperationSpec;
  put?: OperationSpec;
  patch?: OperationSpec;
  delete?: OperationSpec;
  head?: OperationSpec;
  options?: OperationSpec;
}
export interface ExplorerSpec {
  security: Security;
  paths: Record<string, PathSpec>;
  components: { parameters: Record<string, Parameter>; responses: Record<string, { description: string }> };
  'x-g0litellama-proxy-paths': Array<{ path: string; role: string }>;
  'x-g0litellama-desktop-native-routes': Array<{ path: string; method: string; registration: string; responses: OperationSpec['responses'] }>;
}

export interface Operation {
  key: string;
  method: string;
  path: string;
  group: 'Inference' | 'Core API' | 'Desktop';
  title: string;
  detail?: string;
  role?: string;
  parameters: Parameter[];
  statuses: Array<[string, string]>;
  transport: 'http' | 'sse' | 'websocket';
  body?: { example: unknown; required: boolean };
  websocketExample?: unknown;
  public: boolean;
  acceptsKey: boolean;
  desktopOnly: boolean;
  loginSessionOnly: boolean;
  trustedPeerOnly: boolean;
}

function getParameter(spec: ExplorerSpec, parameter: Parameter | { $ref: string }): Parameter | undefined {
  if ('$ref' in parameter) return spec.components.parameters[parameter.$ref.split('/').at(-1) ?? ''];
  return parameter;
}

function operation(spec: ExplorerSpec, path: string, method: string, item: PathSpec, details: OperationSpec): Operation {
  const security = details.security ?? item['x-security'] ?? spec.security;
  const desktopOnly = details['x-desktop-only'] === true;
  const role = spec['x-g0litellama-proxy-paths'].find((proxy) => proxy.path === path)?.role;
  const isProxy = path === '/v1' || path.startsWith('/v1/');
  const media = details.requestBody?.content?.['application/json'];
  return {
    key: `${method} ${path}`,
    method, path, role,
    group: isProxy ? 'Inference' : desktopOnly ? 'Desktop' : 'Core API',
    title: details.summary ?? path,
    detail: details.description,
    parameters: [...(item === details ? [] : item.parameters ?? []), ...(details.parameters ?? [])]
      .flatMap((parameter) => getParameter(spec, parameter) ?? [])
      .filter((parameter) => parameter.in !== 'header'),
    statuses: Object.entries(details.responses ?? {}).map(([status, response]) => [status,
      response.description ?? spec.components.responses[response.$ref?.split('/').at(-1) ?? '']?.description ?? '']),
    transport: details['x-websocket-example'] ? 'websocket' : path.endsWith('/events/stream') ? 'sse' : 'http',
    body: media ? { example: media.example ?? {}, required: details.requestBody?.required === true } : undefined,
    websocketExample: details['x-websocket-example'],
    public: security.length === 0,
    acceptsKey: security.some((requirement) => 'OpenAIAPIKeyBearer' in requirement),
    desktopOnly,
    loginSessionOnly: details['x-login-session-only'] === true,
    trustedPeerOnly: details['x-trusted-peer-only'] === true,
  };
}

export function explorerOperations(spec: ExplorerSpec): Operation[] {
  const operations = Object.entries(spec.paths).flatMap(([path, item]) => {
    if (item['x-any-method']) return [operation(spec, path, 'ANY', item, item)];
    return proxyMethods.flatMap((method) => {
      const details = item[method.toLowerCase() as Lowercase<(typeof proxyMethods)[number]>];
      return details ? [operation(spec, path, method, item, details)] : [];
    });
  });
  for (const native of spec['x-g0litellama-desktop-native-routes']) {
    operations.push(operation(spec, native.path, native.method, {}, {
      summary: native.path.endsWith('/quit') ? 'Quit the application' : 'Open the native folder picker',
      description: native.registration,
      responses: native.responses,
      'x-desktop-only': true,
    }));
  }
  return operations;
}

export function accessLabel(operation: Operation): string {
  if (operation.trustedPeerOnly) return 'Trusted operator address';
  if (operation.loginSessionOnly) return 'Browser login session';
  if (operation.desktopOnly) return operation.path.endsWith('/desktop/session') ? 'Desktop bearer token' : 'Desktop session';
  if (operation.public) return 'Public';
  if (operation.acceptsKey) return 'Operator session or inference API key';
  return 'Operator session';
}

export function availability(operation: Operation, desktop: boolean, serviceMode: boolean, hasStartupToken = false): string | undefined {
  if (operation.desktopOnly && !desktop) return 'Available in the desktop app.';
  if (operation.path.endsWith('/desktop/session') && !hasStartupToken) return 'Requires the desktop startup bearer token.';
  if (operation.loginSessionOnly && desktop) return 'Available to a signed-in browser session.';
  if (operation.trustedPeerOnly && !serviceMode) return 'Requires a service file with a trusted operator address.';
}

export function requiresConfirmation(operation: Operation, method: string, body: string): boolean {
  if (operation.transport === 'websocket') {
    const message = JSON.parse(body) as { type?: string } | null;
    return message?.type !== 'status.get' && message?.type !== 'logs.subscribe';
  }
  if (['GET', 'HEAD', 'OPTIONS'].includes(method)) return false;
  return !(method === 'POST' && (operation.role !== undefined ||
    /\/runners\/\{id\}\/(chat\/completions|embeddings|rerank|systemone)$/.test(operation.path) ||
    operation.path.endsWith('/multimodal') || operation.path.endsWith('/models/huggingface/resolve')));
}

export type Runners = Pick<WorkspaceSnapshot, 'runners' | 'routes' | 'serviceMode'>;

function runnerRole(operation: Operation): string | undefined {
  if (operation.path.endsWith('/embeddings')) return 'embedding';
  if (operation.path.endsWith('/rerank')) return 'reranking';
  if (operation.path.endsWith('/systemone')) return 'decision';
  if (/\/(chat\/completions|completions|responses|multimodal)$/.test(operation.path)) return 'main';
}

export function exampleFor(operation: Operation, runners?: Runners) {
  const role = runnerRole(operation);
  const managed = runners?.runners.filter((runner) => runner.launch && runner.state === 'running' &&
    ['healthy', 'degraded'].includes(runner.health ?? '') && (!role || runner.role === role));
  const routedId = role && runners?.routes[role];
  const proxy = operation.group === 'Inference';
  const runner = proxy ? runners?.runners.find(({ id }) => id === routedId) :
    managed?.find(({ id }) => id === routedId) ?? managed?.[0];
  const modelId = runner?.modelId || runner?.id;
  const fields: Record<string, string> = {};
  for (const param of operation.parameters) {
    fields[param.name] = param.in === 'query' ? '' :
      param.name === 'path' ? 'models' : param.name === 'key' ? 'RUNTIME_KEY' : param.name === 'confirmationId' ? 'CONFIRMATION_ID' :
      operation.path.includes('/runners/') ? runner?.id ?? 'RUNNER_ID' :
        operation.path.includes('/chat/') ? 'SESSION_ID' : operation.path.includes('/benchmarks/') ? 'BENCHMARK_ID' : 'TASK_ID';
  }
  if (operation.method === 'ANY') fields.query = '';
  const template = operation.websocketExample ?? operation.body?.example;
  const data = typeof template === 'object' && template !== null && !Array.isArray(template) ? {
    ...template,
    ...('model' in template && template.model === 'MODEL_ID' && modelId ? { model: modelId } : {}),
    ...('runnerId' in template && template.runnerId === 'RUNNER_ID' && runner ? { runnerId: runner.id } : {}),
  } : template;
  return { fields, body: data === undefined ? '' : JSON.stringify(data, null, 2) };
}

function encodeSegment(value: string) {
  if (!value || value === '.' || value === '..' || /[\\/%\x00-\x1f\x7f]/.test(value)) {
    throw new Error('Enter a valid path segment.');
  }
  return encodeURIComponent(value);
}

export function requestURL(baseOrigin: string, operation: Operation, values: Record<string, string>): URL {
  const path = operation.path.replace(/\{([^}]+)\}/g, (_match, key: string) => {
    const value = values[key]?.trim() ?? '';
    if (!value) throw new Error(`Enter the ${key} path parameter.`);
    return key === 'path' && operation.path === '/v1/{path}' ? value.split('/').map(encodeSegment).join('/') : encodeSegment(value);
  });
  const url = resolveApiURL(baseOrigin, path);
  if (operation.method === 'ANY' && values.query) url.search = new URLSearchParams(values.query.trim()).toString();
  for (const parameter of operation.parameters) {
    if (parameter.in !== 'query') continue;
    const value = values[parameter.name]?.trim();
    if (value) url.searchParams.set(parameter.name, value);
    else if (parameter.required) throw new Error(`Enter the ${parameter.name} query parameter.`);
  }
  return url;
}

export function requestInit(method: string, body: string, credentials: Credentials, key: string, session: Record<string, string>): RequestInit {
  const headers = new Headers(credentials === 'session' ? session : undefined);
  if (credentials === 'key') {
    if (!key.trim()) throw new Error('Enter the inference API key.');
    if (!/^[\x21-\x7e]+$/.test(key.trim())) throw new Error('Enter a valid inference API key.');
    headers.set('Authorization', `Bearer ${key.trim()}`);
  }
  if (body) headers.set('Content-Type', 'application/json');
  return { method, headers, body: body || undefined, credentials: credentials === 'session' ? 'include' : 'omit', redirect: 'error' };
}

export function prepareRequest(baseOrigin: string, operation: Operation, method: string, fields: Record<string, string>,
  body: string, credentials: Credentials, key: string, session: Record<string, string>) {
  try {
    const url = requestURL(baseOrigin, operation, fields);
    const websocket = operation.transport === 'websocket';
    const permitsBody = websocket || (operation.method === 'ANY' || operation.body) && !['GET', 'HEAD'].includes(method);
    const payload = permitsBody ? body.trim() : '';
    if (!payload && (operation.body?.required || websocket)) throw new Error('Enter a JSON request body.');
    if (payload) {
      let parsed: unknown;
      try { parsed = JSON.parse(payload); } catch { throw new Error('Enter valid JSON.'); }
      if (websocket && (!parsed || typeof parsed !== 'object' || !('type' in parsed) || typeof parsed.type !== 'string')) {
        throw new Error('Enter a WebSocket message with a type.');
      }
    }
    return { url, payload, init: requestInit(method, payload, credentials, key, session) };
  } catch (error) {
    return { error: error instanceof Error ? error.message : 'Check the request fields.' };
  }
}

export function requestExample(baseOrigin: string, operation: Operation, method: string, runners?: Runners): string {
  const example = exampleFor(operation, runners);
  const url = requestURL(baseOrigin, operation, example.fields);
  if (operation.transport === 'websocket') {
    url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
    return `const socket = new WebSocket(${JSON.stringify(url.href)});\nsocket.addEventListener('open', () => socket.send(${JSON.stringify(JSON.stringify(operation.websocketExample))}));\nsocket.addEventListener('message', ({ data }) => console.log(data));`;
  }
  const quote = (value: string) => `'${value.replaceAll("'", "'\\''")}'`;
  const parts = [`curl${operation.transport === 'sse' ? ' -N' : ''} -X ${method} ${quote(url.href)}`];
  if (operation.acceptsKey) parts.push("-H 'Authorization: Bearer API_KEY'");
  else if (operation.path.endsWith('/desktop/session')) parts.push("-H 'Authorization: Bearer DESKTOP_SESSION_TOKEN'");
  else if (!operation.public) parts.push("--cookie 'g0litellama_session=SESSION_COOKIE'");
  if (example.body && !operation.path.endsWith('/desktop/session') && method !== 'GET' && method !== 'HEAD') {
    parts.push("-H 'Content-Type: application/json'", `--data-raw ${quote(JSON.stringify(JSON.parse(example.body)))}`);
  }
  return parts.join(' \\\n  ');
}

export async function readPreview(response: Response, onBody: (body: string) => void): Promise<boolean> {
  if (!response.body) return false;
  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  const encoder = new TextEncoder();
  const contentType = response.headers.get('content-type') ?? '';
  const stream = contentType.includes('text/event-stream');
  let body = '';
  let remaining = previewLimit;
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      body += decoder.decode(value.subarray(0, remaining), { stream: true });
      remaining -= value.length;
      if (remaining < 0 || remaining === 0 && stream) {
        onBody(body);
        await reader.cancel();
        return true;
      }
      if (stream) onBody(body);
    }
    body += decoder.decode();
    if (contentType.includes('json')) {
      try {
        const formatted = JSON.stringify(JSON.parse(body), null, 2);
        if (encoder.encode(formatted).length <= previewLimit) body = formatted;
      } catch { /* Show the original response. */ }
    }
    onBody(body);
    return false;
  } finally {
    reader.releaseLock();
  }
}

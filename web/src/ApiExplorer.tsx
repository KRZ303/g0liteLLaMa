import { useEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Braces, Copy, Play, Search, Square } from 'lucide-react';
import { Link } from 'react-router';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Field, FieldLabel } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { NativeSelect } from '@/components/ui/native-select';
import { Textarea } from '@/components/ui/textarea';
import type { ApiClient } from '@/lib/api/client';
import { webSocketURL } from '@/lib/api/websocket';
import { nativeSessionHeaders, nativeSessionToken } from '@/lib/session';
import { runnerRoleLabel, runnerRoles } from '@/features/runners/runners';
import openapi from '../../docs/openapi/g0litellama.openapi.json?raw';
import {
  accessLabel, availability, exampleFor, explorerOperations, prepareRequest, previewLimit, proxyMethods, readPreview,
  requestExample, requiresConfirmation,
  type Credentials, type ExplorerSpec, type Operation, type Runners,
} from './api-explorer';
import { ConfirmDialog, InlineError, toastResult } from './feedback';
import { SectionHeading } from './SectionHeading';

const operations = explorerOperations(JSON.parse(openapi) as ExplorerSpec);
const groups = ['Inference', 'Core API', 'Desktop'] as const;
const initial = operations.find(({ method, path }) => method === 'GET' && path === '/v1/models')!;

interface ExplorerProps {
  api: ApiClient;
  baseOrigin: string;
  desktop: boolean;
  runners?: Runners;
}

function LiveInference({ api, baseOrigin, runners }: Omit<ExplorerProps, 'desktop'>) {
  const models = useQuery({
    queryKey: ['api-explorer-models', baseOrigin, runners?.routes, runners?.runners.map(({ id, modelId, state, health }) => [id, modelId, state, health])],
    queryFn: ({ signal }) => api.request<{ data: Array<{ id: string }> }>('/v1/models', { signal }),
    staleTime: 0,
    gcTime: 0,
  });
  const callable = Array.isArray(models.data?.data) ? models.data.data.filter((model) => typeof model?.id === 'string') : [];
  return <section className="glass-card grid grid-cols-[minmax(0,1.3fr)_minmax(0,1fr)_minmax(0,1fr)] items-start gap-4 p-(--card-pad)" aria-label="Inference access">
    <div className="grid min-w-0 gap-1.5">
      <SectionHeading>Inference base URL</SectionHeading>
      <code className="select-text wrap-anywhere text-xs text-primary">{baseOrigin}/v1</code>
      <p className="text-xs text-secondary-text">Send a bearer <Link className="text-primary underline-offset-2 hover:underline" to="/settings/account">API key</Link> from Account settings.</p>
    </div>
    <div className="grid min-w-0 gap-1.5">
      <SectionHeading>Active routes</SectionHeading>
      <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 text-xs">
        {runnerRoles.map((role) => <div className="contents" key={role}>
          <dt className="text-secondary-text">{runnerRoleLabel(role)}</dt>
          <dd className="font-mono break-all" title={runners?.routes[role]}>{runners?.routes[role] || 'Unrouted'}</dd>
        </div>)}
      </dl>
    </div>
    <div className="grid min-w-0 gap-1.5">
      <SectionHeading>Callable models</SectionHeading>
      {callable.length ? <ul className="max-h-24 overflow-auto text-xs">
        {callable.map(({ id }) => <li className="font-mono wrap-anywhere select-text" key={id}>{id}</li>)}
      </ul> : <p className="text-xs text-secondary-text">
        {models.isPending ? 'Checking callable models…' : models.error ? 'Could not load callable models.' : 'No callable models.'}
      </p>}
    </div>
  </section>;
}

function OperationList({ selected, onSelect }: { selected: Operation; onSelect: (operation: Operation) => void }) {
  const [filter, setFilter] = useState('');
  const query = filter.toLowerCase().trim();
  const matching = operations.filter((operation) =>
    `${operation.method} ${operation.path} ${operation.title} ${operation.group}`.toLowerCase().includes(query));
  return <aside aria-label="API operations" className="glass-card grid min-w-0 content-start gap-3 p-(--card-pad)">
    <Field>
      <FieldLabel htmlFor="api-operation-filter">Find an endpoint</FieldLabel>
      <div className="relative"><Search aria-hidden="true" className="pointer-events-none absolute top-2 left-2 size-4 text-secondary-text" />
        <Input id="api-operation-filter" type="search" value={filter} onChange={(event) => setFilter(event.target.value)}
          placeholder="Method, path, or operation" className="pl-8" autoComplete="off" />
      </div>
    </Field>
    <div className="grid max-h-[60vh] min-w-0 content-start gap-3 overflow-y-auto pr-1">
      {groups.map((group) => {
        const items = matching.filter((operation) => operation.group === group);
        if (!items.length) return null;
        return <section className="grid gap-1" key={group} aria-label={`${group} operations`}>
          <SectionHeading>{group}</SectionHeading>
          {items.map((item) => <Button key={item.key} variant="ghost" title={item.title}
            aria-label={item.key} aria-current={selected.key === item.key ? 'true' : undefined}
            onClick={() => onSelect(item)}
            className="grid h-auto min-h-8 grid-cols-[3.3rem_minmax(0,1fr)] items-start px-1.5 text-left aria-current:bg-[var(--selected)]">
            <span className="mt-0.5 font-mono text-xs font-semibold text-primary">{item.transport === 'websocket' ? 'WS' : item.method}</span>
            <span className="min-w-0 font-mono text-xs wrap-anywhere whitespace-normal">{item.path}</span>
          </Button>)}
        </section>;
      })}
      {!matching.length && <p className="text-secondary-text">No endpoints match.</p>}
    </div>
  </aside>;
}

interface Inspection {
  status?: string;
  headers?: string;
  body?: string;
  message?: string;
  truncated?: boolean;
}

async function observeHTTP(url: URL, init: RequestInit, signal: AbortSignal, update: (result: Inspection) => void) {
  let result: Inspection = {};
  try {
    const received = await fetch(url, { ...init, signal, cache: 'no-store' });
    if (signal.aborted) return;
    const status = `HTTP ${received.status}${received.statusText ? ` ${received.statusText}` : ''}`;
    const headers = [...received.headers.entries()].map(([header, value]) => `${header}: ${value}`).join('\n');
    result = { status, headers };
    update(result);
    const truncated = await readPreview(received, (body) => {
      result = { status, headers, body };
      if (!signal.aborted) update(result);
    });
    if (truncated && !signal.aborted) update({ ...result, truncated });
  } catch {
    if (!signal.aborted) update({ ...result, message: 'The request could not be completed.' });
  }
}

function ResponseInspection({ response, active, sensitive }: { response: Inspection; active: boolean; sensitive: boolean }) {
  const [revealed, setRevealed] = useState(false);
  return <section className="grid min-w-0 content-start gap-2 border-t border-border pt-3" aria-label="Response">
    <div className="flex items-center justify-between gap-2">
      <SectionHeading>Response</SectionHeading>
      {response.status && <Badge variant="outline" className="font-mono" role="status">{response.status}</Badge>}
    </div>
    {response.message && <p role="status" className="text-xs text-secondary-text">{response.message}</p>}
    {!response.status && !response.message && <p className="text-xs text-secondary-text">{active ? 'Waiting for a response…' : 'Send a request to inspect its response.'}</p>}
    {response.headers && <details className="min-w-0 text-xs">
      <summary className="cursor-pointer text-secondary-text">Response headers</summary>
      <pre className="max-h-28 overflow-auto rounded-control border border-border p-2 wrap-anywhere whitespace-pre-wrap">{response.headers}</pre>
    </details>}
    {response.body && (sensitive && !revealed
      ? <Button variant="outline" size="sm" className="justify-self-start" onClick={() => setRevealed(true)}>Reveal response</Button>
      : <pre aria-label="Response body" className="max-h-72 overflow-auto rounded-control border border-border bg-background p-3 text-xs wrap-anywhere whitespace-pre-wrap">{response.body}</pre>)}
    {response.truncated && <p className="text-xs text-secondary-text">Preview stopped at 64 KiB.</p>}
  </section>;
}

function ExplorerRequest({ operation, baseOrigin, desktop, runners }: Omit<ExplorerProps, 'api'> & { operation: Operation }) {
  const initialMethod = operation.method === 'ANY' ? 'GET' : operation.method;
  const example = exampleFor(operation, runners);
  const websocket = operation.transport === 'websocket';
  const canSendBody = operation.method === 'ANY' || operation.body !== undefined || websocket;
  const [method, setMethod] = useState(initialMethod);
  const [fieldEdits, setFields] = useState<Record<string, string>>({});
  const fields = { ...example.fields, ...fieldEdits };
  const [bodyEdit, setBody] = useState<string>();
  const body = bodyEdit ?? (operation.path.endsWith('/desktop/session') ? '' : example.body);
  const [credentials, setCredentials] = useState<Credentials>(operation.public && initialMethod === 'GET' ? 'none' : 'session');
  const [key, setKey] = useState('');
  const [confirmation, setConfirmation] = useState(false);
  const [validation, setValidation] = useState('');
  const [response, setResponse] = useState<Inspection>({});
  const [active, setActive] = useState(false);
  const [connected, setConnected] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const current = useRef<AbortController | null>(null);
  const websocketConnection = useRef<WebSocket | null>(null);
  const unavailable = availability(operation, desktop, runners?.serviceMode === true, nativeSessionToken() !== '');

  useEffect(() => () => { current.current?.abort(); }, []);

  function stop() {
    current.current?.abort();
    current.current = null;
    websocketConnection.current = null;
    setConnected(false);
    setActive(false);
    setResponse((previous) => ({ ...previous, message: 'Stopped.' }));
  }

  function requestData() {
    return prepareRequest(baseOrigin, operation, method, fields, body, credentials, key, nativeSessionHeaders());
  }

  function connectWebSocket(controller: AbortController, payload: string) {
    const token = nativeSessionToken();
    const socket = new WebSocket(webSocketURL(baseOrigin), token ? [`g0session.${token}`] : undefined);
    websocketConnection.current = socket;
    controller.signal.addEventListener('abort', () => socket.close(), { once: true });
    let body = '';
    let remaining = previewLimit;
    const decoder = new TextDecoder();
    const encoder = new TextEncoder();
    socket.onopen = () => {
      if (controller.signal.aborted) return;
      setConnected(true);
      setResponse({ status: 'WebSocket connected' });
      socket.send(payload);
    };
    socket.onmessage = ({ data }: MessageEvent<unknown>) => {
      if (controller.signal.aborted || typeof data !== 'string') return;
      const encoded = encoder.encode(`${data}\n`);
      body += decoder.decode(encoded.subarray(0, remaining));
      remaining -= encoded.length;
      setResponse({ status: 'WebSocket connected', body, truncated: remaining <= 0 });
      if (remaining <= 0) socket.close();
    };
    socket.onerror = () => {
      if (!controller.signal.aborted) setResponse((previous) => ({ ...previous, message: 'The WebSocket connection failed.' }));
    };
    socket.onclose = ({ code }) => {
      if (controller.signal.aborted) return;
      current.current = null;
      websocketConnection.current = null;
      setConnected(false);
      setActive(false);
      setResponse((previous) => ({ ...previous, message: previous.message ?? `WebSocket closed (${code}).` }));
    };
  }

  function send() {
    const request = requestData();
    if (!request.url) {
      setValidation(request.error);
      return;
    }
    setValidation('');
    if (websocketConnection.current?.readyState === WebSocket.OPEN) {
      websocketConnection.current.send(request.payload);
      return;
    }
    const controller = new AbortController();
    if (websocket) connectWebSocket(controller, request.payload);
    else void observeHTTP(request.url, request.init, controller.signal, setResponse).then(() => {
      if (current.current !== controller) return;
      current.current = null;
      setActive(false);
    });
    current.current = controller;
    setAttempt((value) => value + 1);
    setResponse({});
    setActive(true);
  }

  function submit() {
    const request = requestData();
    if (!request.url) {
      setValidation(request.error);
      return;
    }
    setValidation('');
    if (requiresConfirmation(operation, method, request.payload)) setConfirmation(true);
    else send();
  }

  const hasBody = canSendBody && (websocket || !['GET', 'HEAD'].includes(method));
  const code = requestExample(baseOrigin, operation, method, runners);
  const sensitive = operation.path.endsWith('/account/api-key');
  async function copy() {
    try {
      await navigator.clipboard.writeText(code);
      toastResult('Request example', 'copied.');
    } catch {
      toastResult('Request example', 'could not be copied.', { error: true });
    }
  }

  return <section className="glass-card grid min-w-0 content-start gap-3 p-(--card-pad)" aria-label="Request inspector">
    <div className="grid min-w-0 gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant="secondary" className="font-mono text-primary">{websocket ? 'WS' : operation.method}</Badge>
        <code className="text-sm wrap-anywhere select-text">{operation.path}</code>
      </div>
      <SectionHeading>{operation.title}</SectionHeading>
      <dl className="flex flex-wrap gap-x-4 gap-y-1 text-xs">
        <div className="flex gap-2"><dt className="text-secondary-text">Access</dt><dd>{accessLabel(operation)}</dd></div>
        {operation.role && <div className="flex gap-2"><dt className="text-secondary-text">Role</dt><dd>{operation.role}</dd></div>}
      </dl>
      {unavailable && <p className="text-xs text-secondary-text">{unavailable}</p>}
      {(operation.detail || operation.statuses.length > 0) && <details className="text-xs text-secondary-text">
        <summary className="cursor-pointer">Operation details</summary>
        {operation.detail && <p className="mt-2">{operation.detail}</p>}
        {!!operation.statuses.length && <dl className="mt-2 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
          {operation.statuses.map(([status, detail]) => <div key={status} className="contents">
            <dt className="font-mono text-primary-text">{status}</dt><dd>{detail}</dd>
          </div>)}
        </dl>}
      </details>}
    </div>
    <form className="grid min-w-0 gap-3 border-t border-border pt-3" onSubmit={(event) => { event.preventDefault(); submit(); }}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <SectionHeading>Try a request</SectionHeading>
        <div className="flex gap-2">
          <Button type="submit" size="sm" disabled={!!unavailable || (active && !connected)}>
            <Play data-icon="inline-start" aria-hidden="true" />{websocket && !connected ? 'Connect and send' : 'Send'}
          </Button>
          <Button type="button" size="sm" variant="outline" onClick={stop} disabled={!active}>
            <Square data-icon="inline-start" aria-hidden="true" />Stop
          </Button>
        </div>
      </div>
      <div className="grid grid-cols-2 items-start gap-3">
        {!websocket && <Field>
          <FieldLabel htmlFor="api-credentials">Credentials</FieldLabel>
          <NativeSelect id="api-credentials" value={credentials} className="w-full"
            onChange={(event) => { setCredentials(event.target.value as Credentials); setKey(''); }}>
            <option value="session">Current session</option>
            {operation.acceptsKey && <option value="key">Inference API key</option>}
            <option value="none">No credentials</option>
          </NativeSelect>
        </Field>}
        {credentials === 'key' && <Field>
          <FieldLabel htmlFor="api-key-value">Inference API key</FieldLabel>
          <Input type="password" id="api-key-value" value={key} onChange={(event) => setKey(event.target.value)}
            autoComplete="off" spellCheck={false} />
        </Field>}
        {operation.method === 'ANY' && <Field>
          <FieldLabel htmlFor="api-method">Method</FieldLabel>
          <NativeSelect id="api-method" value={method} className="w-full" onChange={(event) => setMethod(event.target.value)}>
            {proxyMethods.map((value) => <option key={value}>{value}</option>)}
          </NativeSelect>
        </Field>}
        {operation.method === 'ANY' && <Field className="col-span-2">
          <FieldLabel htmlFor="api-query-string">Query string</FieldLabel>
          <Input id="api-query-string" value={fields.query ?? ''} autoComplete="off" spellCheck={false}
            onChange={(event) => setFields({ ...fieldEdits, query: event.target.value })} />
        </Field>}
        {operation.parameters.map(({ name, in: location, description }) => <Field key={`${location}:${name}`}>
          <FieldLabel htmlFor={`api-param-${name}`}>{name} ({location})</FieldLabel>
          <Input id={`api-param-${name}`} title={description} value={fields[name] ?? ''} autoComplete="off" spellCheck={false}
            onChange={(event) => setFields({ ...fieldEdits, [name]: event.target.value })} />
        </Field>)}
      </div>
      {hasBody && <Field>
        <FieldLabel htmlFor="api-body">{websocket ? 'Message (JSON)' : 'Request body (JSON)'}</FieldLabel>
        <Textarea id="api-body" spellCheck={false} autoComplete="off" value={body} className="min-h-24 font-mono text-xs"
          rows={Math.min(11, Math.max(4, example.body.split('\n').length))} onChange={(event) => setBody(event.target.value)} />
      </Field>}
      <InlineError message={validation} onDismiss={() => setValidation('')} />
    </form>
    <div className="flex items-start gap-2 border-t border-border pt-3">
      <details className="min-w-0 flex-1 text-xs">
        <summary className="cursor-pointer py-1.5 text-secondary-text"><Braces aria-hidden="true" className="mr-1 inline size-3.5" />{websocket ? 'JavaScript example' : 'cURL example'}</summary>
        <pre className="overflow-auto rounded-control border border-border bg-background p-2 wrap-anywhere whitespace-pre-wrap">{code}</pre>
      </details>
      <Button variant="outline" size="sm" onClick={() => void copy()}><Copy data-icon="inline-start" aria-hidden="true" />Copy example</Button>
    </div>
    <ResponseInspection key={attempt} response={response} active={active} sensitive={sensitive} />
    <ConfirmDialog open={confirmation} onOpenChange={setConfirmation} title="Send this request?" confirm="Send request"
      effect={operation.title + '. The request can change the running application.'} onConfirm={send} />
  </section>;
}

export default function ApiExplorer({ api, baseOrigin, desktop, runners }: ExplorerProps) {
  const [selected, setSelected] = useState(initial);
  return <div className="grid content-start gap-3">
    <LiveInference api={api} baseOrigin={baseOrigin} runners={runners} />
    {runners?.serviceMode && <p className="px-1 text-xs text-secondary-text">This listener applies its service file peer policy to every request.</p>}
    <div className="grid min-w-0 grid-cols-[minmax(17rem,0.8fr)_minmax(0,1.65fr)] items-start gap-3">
      <OperationList selected={selected} onSelect={setSelected} />
      <ExplorerRequest key={selected.key} operation={selected} baseOrigin={baseOrigin} desktop={desktop} runners={runners} />
    </div>
  </div>;
}

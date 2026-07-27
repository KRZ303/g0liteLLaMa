<script lang="ts">
  import type { WorkspaceSnapshot } from '../../lib/workspace';
  import { healthSummary } from '../../lib/workspace';

  interface RecentEvent {
    id: string;
    revision: number;
    type: string;
    source?: string;
    time: string;
  }

  let {
    snapshot,
    recentEvents,
    onNavigate,
    onCancelTask,
  }: {
    snapshot?: WorkspaceSnapshot;
    recentEvents: readonly RecentEvent[];
    onNavigate: (path: '/' | '/runners' | '/launch' | '/resources' | '/system') => void;
    onCancelTask: (id: string) => void;
  } = $props();

  const roleNames = { main: 'Main', embedding: 'Embedding', reranking: 'Reranking' } as const;
  type NavigationPath = '/' | '/runners' | '/launch' | '/resources' | '/system';
  interface RecoveryAction {
    label: string;
    reason: string;
    path: NavigationPath;
  }

  const activeTask = (status: string) => status === 'pending' || status === 'running';
  const roleRunner = (role: keyof typeof roleNames) => snapshot?.runners.find((runner) => runner.id === snapshot?.routes[role]);
  const endpointEvidence = (port: number | undefined, managed: boolean) => !managed
    ? 'External endpoint hidden'
    : port !== undefined
      ? `Managed port ${port}`
      : 'Managed port not reported';
  const readinessBackend = (backend: string) => /^cuda\d+$/i.test(backend) ? 'cuda' : backend;
  const backendFor = (runtime: string, backend: string) => snapshot?.readiness.backends.find((record) => record.runtime === runtime && record.backend === readinessBackend(backend));
  const backendNeedsRecovery = () => Object.values(snapshot?.routes ?? {}).some((runnerID) => {
    const runner = snapshot?.runners.find((candidate) => candidate.id === runnerID);
    if (runner === undefined || !runner.launch) return false;
    const record = backendFor(runner.runtime, runner.backend);
    return record === undefined || record.state === 'missing' || record.state === 'unsupported' || record.state === 'unknown';
  });
  const modelsNeedRecovery = () => snapshot?.models.some((model) => model.required && model.state !== 'present') === true;
  const recoveryActions = (healthChecks: readonly string[]): RecoveryAction[] => [
    ...(healthChecks.some((check) => check.includes('route'))
      ? [{ label: 'Launch a missing route', reason: 'A required role route is not ready.', path: '/launch' as const }]
      : []),
    ...(snapshot?.status.persistenceError
      ? [{ label: 'Review persistence health', reason: 'The service reported a persistence error.', path: '/system' as const }]
      : []),
    ...(backendNeedsRecovery()
      ? [{ label: 'Review backend readiness', reason: 'A measured backend is missing, unsupported, or unknown.', path: '/system' as const }]
      : []),
    ...(modelsNeedRecovery()
      ? [{ label: 'Restore required models', reason: 'A required model is not present.', path: '/resources' as const }]
      : []),
  ].slice(0, 3);
</script>

{#if snapshot === undefined}
  <section class="workspace-empty" aria-live="polite"><p>Loading operational state…</p></section>
{:else}
  {@const health = healthSummary(snapshot)}
  <section class={`overview-health health-${health.state}`} aria-labelledby="overall-health-title">
    <p class="eyebrow">Overall health</p>
    <h2 id="overall-health-title">{health.state}</h2>
    <ul>{#each health.checks as check}<li>{check}</li>{/each}</ul>
  </section>

  <section class="metric-grid" aria-label="Measured service state">
    <article><span>Service</span><strong>{String(snapshot.status.state ?? 'unknown')}</strong><small>{String(snapshot.status.detail ?? 'No detail supplied.')}</small></article>
    <article><span>Persistence</span><strong>{String(snapshot.status.persistence ?? 'unknown')}</strong><small>{String(snapshot.status.persistenceError ?? 'No persistence error reported.')}</small></article>
    <article><span>Hardware</span><strong>{String(snapshot.hardware.os ?? 'unknown')}</strong><small>{String(snapshot.hardware.architecture ?? 'No architecture supplied.')}</small></article>
    <article><span>Backend readiness</span><strong>{snapshot.readiness.backends.filter((record) => record.state === 'available' || record.state === 'likely').length}/{snapshot.readiness.backends.length} viable</strong><small>{snapshot.readiness.doctorMessages[0] || 'No backend doctor message.'}</small></article>
    <article><span>Models</span><strong>{snapshot.models.filter((model) => model.state === 'present').length}/{snapshot.models.length} present</strong><small>Required models are evaluated in overall health.</small></article>
  </section>

  <section class="role-lanes" aria-labelledby="role-lanes-title">
    <div class="section-heading"><div><p class="eyebrow">Routes</p><h2 id="role-lanes-title">Independent role lanes</h2></div><button type="button" onclick={() => onNavigate('/runners')}>Open runners</button></div>
    <div class="role-lane-grid">
      {#each Object.entries(roleNames) as [role, label]}
        {@const runner = roleRunner(role as keyof typeof roleNames)}
        <article class={`role-card role-${role}`}>
          <p>{label}</p>
          {#if runner}
            {@const backend = backendFor(runner.runtime, runner.backend)}
            <h3>{runner.id}</h3>
            <dl class="detail-list">
              <div><dt>Endpoint</dt><dd>{endpointEvidence(runner.port, runner.launch)}</dd></div>
              <div><dt>Runtime</dt><dd>{runner.runtime || 'unknown'}</dd></div><div><dt>Model</dt><dd>{runner.modelId || 'unknown'}</dd></div>
              <div><dt>State</dt><dd>{runner.state}</dd></div><div><dt>Health</dt><dd>{runner.health || 'unknown'}</dd></div>
              <div><dt>Backend</dt><dd>{runner.backend} · {backend?.state || 'unknown'}</dd></div>
            </dl>
            <button type="button" onclick={() => onNavigate('/runners')}>Inspect runner</button>
          {:else}
            <h3>Not routed</h3><p>No measured route is available.</p><button type="button" onclick={() => onNavigate('/launch')}>Launch runner</button>
          {/if}
        </article>
      {/each}
    </div>
  </section>

  <section class="task-panel" aria-labelledby="tasks-title">
    <div class="section-heading"><div><p class="eyebrow">Tasks</p><h2 id="tasks-title">Active and recent work</h2></div></div>
    {#if snapshot.tasks.length === 0}<p class="workspace-muted">No task projection is active.</p>
    {:else}<ul class="task-list">{#each snapshot.tasks as task (task.id)}<li><div><strong>{task.kind || 'task'} · {task.status}</strong><small>{task.progress?.message || task.summary || task.error || task.events?.at(-1)?.message || task.id}</small>{#if task.progress?.percent !== undefined}<progress max="100" value={task.progress.percent}>{task.progress.percent}%</progress>{/if}</div>{#if activeTask(task.status)}<button type="button" onclick={() => onCancelTask(task.id)}>Cancel task</button>{/if}</li>{/each}</ul>{/if}
  </section>

  <section class="recent-events" aria-labelledby="recent-events-title">
    <div class="section-heading"><div><p class="eyebrow">Durable activity</p><h2 id="recent-events-title">Recent events</h2></div></div>
    {#if recentEvents.length === 0}<p class="workspace-muted">No replayed events in this session.</p>
    {:else}<ol>{#each recentEvents as event (event.revision)}<li><time>{new Date(event.time).toLocaleTimeString()}</time><strong>{event.type}</strong><small>{event.source || 'unknown source'} · revision {event.revision}</small></li>{/each}</ol>{/if}
  </section>

  {#if health.state !== 'ready'}
    <section class="next-actions" aria-labelledby="next-actions-title">
      <p class="eyebrow">Recovery</p><h2 id="next-actions-title">Next actions</h2>
      <div>
        {#each recoveryActions(health.checks) as action (action.label)}
          <button type="button" onclick={() => onNavigate(action.path)}><strong>{action.label}</strong><small>Why? {action.reason}</small></button>
        {/each}
      </div>
    </section>
  {/if}
{/if}

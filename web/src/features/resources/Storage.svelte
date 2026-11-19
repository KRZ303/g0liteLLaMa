<script lang="ts">
  import type { ApiClient } from '../../lib/api';
  import { storageFields, storageSettings, updateHost, type HostConfiguration, type HostPathField } from './resources';

  let {
    api,
    host = $bindable(),
    showDerived = false,
    onBrowse,
    onQuit,
    onActivity,
    onAnnounce,
  }: {
    api?: ApiClient;
    host: HostConfiguration;
    showDerived?: boolean;
    onBrowse?: () => Promise<string | null>;
    onQuit?: () => Promise<void>;
    onActivity: (message: string, tone: 'success' | 'danger') => void;
    onAnnounce: (message: string) => void;
  } = $props();

  let edits = $state<Partial<Record<HostPathField, string>>>({});
  let errors = $state<Partial<Record<HostPathField | 'quit', string>>>({});
  let busy = $state<HostPathField>();
  let settings = $derived(storageSettings(host));
  let restartRequired = $derived(settings.some(({ setting }) => setting.restartRequired));

  function reportError(key: HostPathField | 'quit', error: unknown, fallback: string): void {
    const detail = error instanceof Error ? error.message.trim() : '';
    errors[key] = detail || fallback;
    onActivity(errors[key], 'danger');
    onAnnounce(errors[key]);
  }

  async function save(field: HostPathField, browse = false): Promise<void> {
    if (api === undefined || busy !== undefined) return;
    busy = field;
    delete errors[field];
    try {
      if (browse) {
        const chosen = await onBrowse?.();
        if (!chosen?.trim()) return;
        edits[field] = chosen;
      }
      host = await updateHost(api, field, edits[field] ?? host[field].savedNextStart);
      delete edits[field];
      onActivity(`${storageFields[field]} saved for next start.`, 'success');
      onAnnounce('Storage path saved for next start. Existing files stay in place.');
    } catch (error) {
      reportError(field, error, browse ? 'Directory picker or save failed.' : 'Path could not be saved.');
    } finally {
      busy = undefined;
    }
  }

  async function quit(): Promise<void> {
    delete errors.quit;
    try {
      await onQuit?.();
    } catch (error) {
      reportError('quit', error, 'Quit failed. Close the app to apply the saved paths on restart.');
    }
  }
</script>

<section class="resource-section storage-section" aria-labelledby="storage-title">
  <header>
    <h2 id="storage-title">Storage</h2>
    {#if restartRequired}
      <div class="restart-notice">
        <p role="status"><strong>Restart required</strong> · {onQuit ? 'Start the app again to apply.' : 'Restart the core to apply.'}</p>
        {#if onQuit}<button type="button" onclick={() => void quit()}>Quit</button>{/if}
      </div>
    {/if}
  </header>
  {#if errors.quit}<p class="operation-error" role="alert">{errors.quit}</p>{/if}
  <p class="storage-description">Saved paths apply on the next start. Existing files stay in place.</p>
  <div class="storage-cards">
    {#each settings as { field, label, setting } (field)}
      <article class="path-card">
        <div class="path-heading">
          <h3>{label}</h3>
          <span class="status" class:warning={setting.restartRequired}>{setting.restartRequired ? 'Restart required' : 'Current'}</span>
        </div>
        <dl>
          <div><dt>Current</dt><dd><code>{setting.current}</code></dd></div>
          <div><dt>Saved next start</dt><dd><code>{setting.savedNextStart}</code></dd></div>
          <div><dt>Source</dt><dd>{setting.source}{setting.overrideActive ? ' · active override' : ''}</dd></div>
        </dl>
        {#if field === 'applicationHome'}
          <p>{host.runtimeFolderFollowsApplicationHome
            ? 'The new home starts without your account, database, probe results, and runtimes stored in this home.'
            : 'The new home starts without your account, database, and probe results.'}</p>
          {#if !onQuit}<p>Run <code>g0litellama set-password</code> for the new home before the next start.</p>{/if}
        {/if}
        <form onsubmit={(event) => { event.preventDefault(); void save(field); }}>
          <label>
            <span>{label} path</span>
            <input value={edits[field] ?? setting.savedNextStart} oninput={(event) => { edits[field] = event.currentTarget.value; }} spellcheck="false" />
          </label>
          {#if onBrowse}<button type="button" onclick={() => void save(field, true)} disabled={busy !== undefined}>Browse…</button>{/if}
          <button class="btn-primary" type="submit" disabled={busy !== undefined}>{busy === field ? 'Saving…' : 'Save next start'}</button>
        </form>
        {#if errors[field]}<p class="operation-error" role="alert">{errors[field]} Choose an absolute writable directory, then retry.</p>{/if}
      </article>
    {/each}
  </div>
  {#if showDerived}
    {@const paths = { Database: host.database, 'LiteRT runtimes': host.liteRTRuntimes, 'llama.cpp runtimes': host.llamaRuntimes, 'Backend config': host.backendConfig }}
    <dl class="derived-paths">
      {#each Object.entries(paths) as [label, path] (label)}
        <div><dt>{label}</dt><dd><code>{path.path}</code><small>{path.source}{path.overrideActive ? ' override' : ''}</small></dd></div>
      {/each}
    </dl>
  {/if}
</section>

<style>
  .storage-section { margin-top: .8rem; padding: .9rem; }
  header, .path-heading, .restart-notice { display: flex; align-items: center; gap: .65rem; }
  header, .path-heading { justify-content: space-between; }
  header { padding-bottom: .55rem; border-bottom: 1px solid var(--hairline); }
  h2, h3 { margin: .05rem 0; font-size: 15px; }
  .storage-description, .path-card > p { margin: .35rem 0; color: var(--secondary-text); font-size: .85rem; }
  .path-card > .operation-error { color: var(--danger); }
  .restart-notice { color: var(--warning); }
  .storage-cards { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: .65rem; margin-top: .7rem; }
  .path-card { display: flex; flex-direction: column; min-width: 0; padding: .8rem; border-radius: var(--radius-surface); background: color-mix(in srgb, var(--surface) 92%, transparent); box-shadow: var(--edge); }
  .path-card dl div { display: grid; grid-template-columns: 7.5rem minmax(0, 1fr); gap: .5rem; }
  .path-card dd, .derived-paths dd { min-width: 0; }
  code { overflow-wrap: anywhere; }
  .status { flex-shrink: 0; padding: .15rem .5rem; border-radius: 999px; background: var(--raised); color: var(--secondary-text); font-size: 10px; font-weight: 600; letter-spacing: .05em; text-transform: uppercase; }
  .status.warning { color: var(--warning); }
  form { display: flex; flex-wrap: wrap; gap: .45rem; align-items: end; margin-top: auto; padding-top: .35rem; }
  label { flex: 1 1 10rem; display: grid; min-width: 0; gap: .25rem; color: var(--secondary-text); font-size: 10px; font-weight: 600; letter-spacing: .06em; text-transform: uppercase; }
  input { min-width: 0; min-height: 34px; padding: 0 .6rem; border: 1px solid transparent; border-radius: var(--radius-control); color: var(--primary-text); background: var(--raised); box-shadow: var(--edge); font-size: 12px; }
  button { min-height: 34px; padding: 0 11px; border-radius: var(--radius-control); font-size: 12px; font-weight: 500; }
  .derived-paths { grid-template-columns: repeat(2, minmax(0, 1fr)); margin-top: .85rem; }
  .derived-paths > div { display: grid; grid-template-columns: 7rem minmax(0, 1fr); }
  .derived-paths small { display: block; color: var(--secondary-text); }
</style>

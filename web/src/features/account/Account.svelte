<script lang="ts">
  import { tick } from 'svelte';
  import { Button } from '$lib/components/ui/button';
  import { Input } from '$lib/components/ui/input';
  import { ApiError, type ApiClient } from '$lib/api';

  let { api, username, apiAddress, desktop, onSignOut }: {
    api: ApiClient;
    username: string;
    apiAddress: string;
    desktop: boolean;
    onSignOut: () => void;
  } = $props();

  let changing = $state(false);
  let currentPassword = $state('');
  let newPassword = $state('');
  let currentField = $state<HTMLInputElement | null>(null);
  let newField = $state<HTMLInputElement | null>(null);
  let changeButton = $state<HTMLButtonElement | HTMLAnchorElement | null>(null);
  let apiKey = $state('');
  let busy = $state(false);
  let error = $state('');
  let status = $state('');
  const passwordHint = 'Use at least 8 characters.';

  async function showPasswordForm(): Promise<void> {
    error = status = '';
    changing = true;
    await tick();
    currentField?.focus();
  }

  async function closePasswordForm(): Promise<void> {
    currentPassword = newPassword = '';
    changing = false;
    await tick();
    changeButton?.focus();
  }

  async function changePassword(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (busy) return;
    error = status = '';
    if ([...newPassword].length < 8) {
      error = passwordHint;
      newField?.focus();
      return;
    }
    busy = true;
    const body = JSON.stringify({ currentPassword, newPassword });
    currentPassword = newPassword = '';
    try {
      await api.request('/g0litellama/v1/account/password', {
        method: 'PATCH', headers: { 'content-type': 'application/json' }, body,
      });
      if (desktop) {
        busy = false;
        status = 'Password changed.';
        await closePasswordForm();
      } else {
        onSignOut();
      }
    } catch (cause) {
      error = cause instanceof ApiError && cause.status === 403
        ? 'Current password is incorrect.'
        : 'The password could not be changed.';
    } finally {
      busy = false;
      if (error) {
        await tick();
        currentField?.focus();
      }
    }
  }

  async function loadKey(replace = false): Promise<void> {
    if (busy) return;
    apiKey = error = status = '';
    busy = true;
    try {
      const result = await api.request<{ apiKey: string }>('/g0litellama/v1/account/api-key', {
        method: replace ? 'POST' : 'GET',
      });
      apiKey = result.apiKey;
      if (replace) status = 'API key replaced.';
    } catch {
      error = replace ? 'The API key could not be replaced.' : 'The API key could not be loaded.';
    } finally {
      busy = false;
    }
  }

  async function copyKey(): Promise<void> {
    error = status = '';
    try {
      await navigator.clipboard.writeText(apiKey);
      status = 'API key copied.';
    } catch {
      error = 'Copy is unavailable. Select the API key field and copy it.';
    }
  }

  async function signOut(): Promise<void> {
    if (busy) return;
    apiKey = error = status = '';
    busy = true;
    try {
      await api.request('/g0litellama/v1/account/logout', { method: 'POST' });
      onSignOut();
    } catch {
      error = 'Sign-out failed. Try again.';
    } finally {
      busy = false;
    }
  }
</script>

<dl>
  <div><dt>Username</dt><dd>{username}</dd></div>
  <div><dt>API address</dt><dd><code>{apiAddress}</code></dd></div>
</dl>

<div class="account-actions">
  {#if !changing}
    <Button variant="glass" disabled={busy} bind:ref={changeButton} onclick={() => void showPasswordForm()}>Change password</Button>
  {/if}
  {#if !desktop}
    <Button variant="glass" disabled={busy} onclick={() => void signOut()}>Sign out</Button>
  {/if}
</div>

{#if changing}
  <form method="post" onsubmit={(event) => void changePassword(event)}>
    <div>
      <label for="account-current-password">Current password</label>
      <Input id="account-current-password" type="password" autocomplete="current-password" required disabled={busy} bind:ref={currentField} bind:value={currentPassword} />
    </div>
    <div>
      <label for="account-new-password">New password</label>
      <Input id="account-new-password" type="password" autocomplete="new-password" aria-describedby="account-new-password-hint" aria-invalid={error === passwordHint || undefined} required disabled={busy} bind:ref={newField} bind:value={newPassword} />
      {#if error === passwordHint}
        <p id="account-new-password-hint" class="error" role="alert">{passwordHint}</p>
      {:else}
        <p id="account-new-password-hint" class="hint">{passwordHint}</p>
      {/if}
    </div>
    <div class="account-actions">
      <Button type="submit" disabled={busy}>Save password</Button>
      <Button variant="glass" disabled={busy} onclick={() => { error = ''; void closePasswordForm(); }}>Cancel</Button>
    </div>
  </form>
{/if}

<div class="account-key">
  <p>Replacing the API key immediately revokes the current key.</p>
  {#if apiKey}
    <label for="account-api-key">API key</label>
    <Input id="account-api-key" class="key-value" type="text" value={apiKey} readonly autocomplete="off" spellcheck={false} />
  {/if}
  <div class="account-actions">
    <Button variant="glass" disabled={busy} onclick={() => { if (apiKey) apiKey = error = status = ''; else void loadKey(); }}>{apiKey ? 'Hide API key' : 'Show API key'}</Button>
    {#if apiKey}
      <Button variant="glass" disabled={busy} onclick={() => void copyKey()}>Copy API key</Button>
    {/if}
    <Button variant="glass" disabled={busy} onclick={() => void loadKey(true)}>Replace API key</Button>
  </div>
</div>
{#if error && error !== passwordHint}<p class="error" role="alert">{error}</p>{/if}
{#if status}<p class="status" role="status">{status}</p>{/if}

<style>
  dl { display: grid; gap: 5px; margin: 0; }
  dl div { display: grid; grid-template-columns: 8rem minmax(0, 1fr); gap: 10px; }
  dt, label { color: var(--secondary-text); font-weight: 600; }
  dd { margin: 0; overflow-wrap: anywhere; }
  label { display: block; margin-bottom: 6px; }
  dt, dd, label, p { font-size: 13px; }
  form { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; max-width: 560px; margin-top: 12px; }
  form .account-actions { grid-column: 1 / -1; margin-top: 0; }
  .account-actions { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 10px; }
  .account-actions:empty { display: none; }
  .account-key { margin-top: 14px; padding-top: 10px; border-top: 1px solid var(--hairline); }
  .account-key p { margin: 0 0 8px; color: var(--secondary-text); }
  .account-key :global(.key-value) { width: min(100%, 560px); font-family: var(--font-mono); }
  .hint { margin: 6px 0 0; color: var(--secondary-text); }
  .error { margin: 8px 0 0; color: var(--danger); }
  .status { margin: 8px 0 0; color: var(--success); }
</style>

<script lang="ts">
  import { Button } from '$lib/components/ui/button';
  import { Input } from '$lib/components/ui/input';
  import { onMount, tick } from 'svelte';
  import { ApiError, type ApiClient } from '$lib/api';

  let { create, api, onComplete }: { create: boolean; api: ApiClient; onComplete: () => Promise<void> } = $props();

  let username = $state('');
  let password = $state('');
  let error = $state('');
  let pending = $state(false);
  let usernameField = $state<HTMLInputElement | null>(null);
  let passwordField = $state<HTMLInputElement | null>(null);
  const title = $derived(create ? 'Create account' : 'Sign in');
  const passwordHint = 'Use at least 8 characters.';

  onMount(() => usernameField?.focus());

  async function submit(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (pending) return;
    error = '';
    if (create && [...password].length < 8) {
      error = passwordHint;
      passwordField?.focus();
      return;
    }
    pending = true;
    const body = JSON.stringify({ username, password });
    password = '';
    try {
      await api.request(create ? '/g0litellama/v1/account' : '/g0litellama/v1/account/login', {
        method: 'POST', headers: { 'content-type': 'application/json' }, body,
      });
      await onComplete();
    } catch (cause) {
      if (!create && cause instanceof ApiError && cause.status === 401) {
        error = 'Username or password is incorrect.';
      } else if (cause instanceof ApiError && cause.status === 400) {
        error = 'Enter a valid username and password.';
      } else {
        error = create ? 'The account could not be created.' : 'Sign-in failed. Check the service and try again.';
      }
    } finally {
      pending = false;
      if (error) {
        await tick();
        passwordField?.focus();
      }
    }
  }
</script>

<main class="gate" aria-labelledby="account-form-title">
  <section class="gate-card">
    <header class="gate-brand"><span class="brand-mark" aria-hidden="true">G0</span><strong>g0liteLLaMa</strong></header>
    <h1 id="account-form-title">{title}</h1>
    <form method="post" onsubmit={(event) => void submit(event)}>
      <label for="account-username">Username</label>
      <Input id="account-username" name="username" autocomplete="username" spellcheck={false} required disabled={pending} bind:ref={usernameField} bind:value={username} />
      <label for="account-password">Password</label>
      <Input id="account-password" name="password" type="password" autocomplete={create ? 'new-password' : 'current-password'} aria-describedby={create ? 'account-password-hint' : undefined} aria-invalid={error === passwordHint || undefined} required disabled={pending} bind:ref={passwordField} bind:value={password} />
      {#if create && error !== passwordHint}<p id="account-password-hint" class="hint">{passwordHint}</p>{/if}
      {#if error}<p id={error === passwordHint ? 'account-password-hint' : undefined} class="error" role="alert">{error}</p>{/if}
      <Button type="submit" size="lg" disabled={pending}>{pending ? (create ? 'Creating account…' : 'Signing in…') : title}</Button>
    </form>
  </section>
</main>

<style>
  .gate { display: grid; min-height: 100dvh; place-items: center; padding: 32px; }
  .gate-card { width: min(100%, 420px); padding: 32px; border: 1px solid var(--glass-border); border-radius: var(--radius-surface); background: var(--surface); box-shadow: var(--glass-highlight), var(--glass-drop); }
  .gate-brand { display: flex; align-items: center; gap: 10px; }
  h1 { margin: 24px 0 18px; font-family: var(--font-display); font-size: 28px; font-weight: 650; }
  form { display: grid; gap: 8px; }
  label { color: var(--secondary-text); font-size: 13px; font-weight: 600; }
  label:not(:first-child) { margin-top: 6px; }
  form :global(button) { margin-top: 12px; }
  .hint { margin: 0; color: var(--secondary-text); font-size: 13px; }
  .error { margin: 4px 0 0; color: var(--danger); font-size: 13px; }
</style>

import { useQuery } from '@tanstack/react-query';
import { useRef, useState } from 'react';
import { Button } from '@/components/ui/button';
import { Field, FieldLabel } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import {
  changeAccountPassword, passwordFailure, passwordHint, readAPIKey, validNewPassword,
} from '@shared/features/account/account';
import type { ApiClient } from '@shared/lib/api/client';
import { ConfirmDialog, InlineError, feedbackError, useFeedbackMutation } from './feedback';
import { createQueries } from './queries';
import { SectionHeading } from './SectionHeading';

export function AccountSettings({ api, apiAddress, onSignOut, onPasswordChanged }: {
  api: ApiClient; apiAddress: string; onSignOut?: () => Promise<void>; onPasswordChanged: () => void;
}) {
  const account = useQuery(createQueries(api).account);
  const [changing, setChanging] = useState(false);
  const [key, setKey] = useState('');
  const [keyError, setKeyError] = useState('');
  const [readingKey, setReadingKey] = useState(false);
  const [replaceOpen, setReplaceOpen] = useState(false);
  const [validation, setValidation] = useState('');
  const passwordButton = useRef<HTMLButtonElement>(null);
  const currentField = useRef<HTMLInputElement>(null);
  const newField = useRef<HTMLInputElement>(null);

  const password = useFeedbackMutation({
    request: () => changeAccountPassword(api, currentField.current?.value ?? '', newField.current?.value ?? '')
      .catch((error: unknown) => { throw new Error(passwordFailure(error)); }),
    object: 'Password', success: 'changed.', failure: 'could not be changed.', change: 'account',
  });
  const replace = useFeedbackMutation({
    request: async () => { setKey(await readAPIKey(api, true)); },
    object: 'API key', success: 'replaced.', failure: 'could not be replaced.',
  });
  const logout = useFeedbackMutation({
    request: async () => { await onSignOut?.(); },
    object: 'Account', success: 'signed out.', failure: 'could not sign out.', change: 'account',
  });
  const copy = useFeedbackMutation({
    request: (target: 'API address' | 'API key') => navigator.clipboard.writeText(target === 'API key' ? key : apiAddress),
    object: (target) => target, success: 'copied.', failure: 'could not be copied.',
  });
  const busy = password.isPending || logout.isPending || readingKey || replace.isPending;

  function dismissPasswordError() {
    password.reset();
    setValidation('');
  }

  function closePassword() {
    setChanging(false);
    requestAnimationFrame(() => passwordButton.current?.focus());
  }

  async function savePassword() {
    if (busy) return;
    dismissPasswordError();
    if (!validNewPassword(newField.current?.value ?? '')) {
      setValidation(passwordHint);
      newField.current?.focus();
      return;
    }
    try {
      await password.mutateAsync();
      closePassword();
      onPasswordChanged();
    } catch {
      requestAnimationFrame(() => currentField.current?.focus());
    }
  }

  async function showKey() {
    if (busy) return;
    setKeyError('');
    if (key) {
      setKey('');
      return;
    }
    setReadingKey(true);
    try {
      setKey(await readAPIKey(api));
    } catch (error) {
      setKeyError(feedbackError(error, 'The API key could not be loaded.'));
    }
    setReadingKey(false);
  }

  return <section className="glass-card grid gap-4 p-[var(--card-pad)]">
    <SectionHeading>Account and API key</SectionHeading>
    <dl className="grid gap-2">
      <div className="flex gap-3"><dt className="w-24 text-secondary-text">Username</dt><dd>{account.data?.username ?? 'Loading…'}</dd></div>
      <div className="flex items-center gap-3">
        <dt className="w-24 text-secondary-text">API address</dt>
        <dd className="flex items-center gap-2"><code>{apiAddress}</code>
          <Button variant="outline" size="sm" aria-label="Copy API address" disabled={copy.isPending}
            onClick={() => copy.mutate('API address')}>Copy</Button>
        </dd>
      </div>
    </dl>
    <div className="flex flex-wrap gap-2">
      {!changing && <Button ref={passwordButton} variant="outline" disabled={busy}
        onClick={() => { dismissPasswordError(); setChanging(true); requestAnimationFrame(() => currentField.current?.focus()); }}>Change password</Button>}
      {onSignOut && <Button variant="outline" disabled={busy} onClick={() => logout.mutate()}>Sign out</Button>}
    </div>
    {changing && <form className="grid max-w-lg gap-3" method="post" onSubmit={(event) => { event.preventDefault(); void savePassword(); }}>
      <Field>
        <FieldLabel htmlFor="settings-current-password">Current password</FieldLabel>
        <Input id="settings-current-password" type="password" autoComplete="current-password" required ref={currentField}
          disabled={password.isPending} onInput={dismissPasswordError} />
      </Field>
      <Field>
        <FieldLabel htmlFor="settings-new-password">New password</FieldLabel>
        <Input id="settings-new-password" type="password" autoComplete="new-password" required ref={newField}
          disabled={password.isPending} aria-describedby="settings-password-hint" aria-invalid={Boolean(validation)} onInput={dismissPasswordError} />
        <p id="settings-password-hint" className="text-secondary-text">{passwordHint}</p>
      </Field>
      <InlineError message={validation || password.error?.message} onDismiss={dismissPasswordError} />
      <div className="flex gap-2">
        <Button type="submit" disabled={busy}>Save password</Button>
        <Button type="button" variant="outline" disabled={busy} onClick={closePassword}>Cancel</Button>
      </div>
    </form>}
    <div className="grid gap-2 border-t border-[color:var(--hairline)] pt-4">
      <h3 className="font-semibold">API key</h3>
      {key && <Input className="max-w-2xl font-mono" aria-label="API key" value={key} readOnly autoComplete="off" spellCheck={false} />}
      <div className="flex gap-2">
        <Button variant="outline" disabled={busy} onClick={() => void showKey()}>{key ? 'Hide API key' : 'Show API key'}</Button>
        {key && <Button variant="outline" disabled={busy || copy.isPending} onClick={() => copy.mutate('API key')}>Copy API key</Button>}
        <ConfirmDialog open={replaceOpen} onOpenChange={setReplaceOpen} title="Replace API key?"
          effect="The current key stops working at once." confirm="Replace API key" onConfirm={() => replace.mutateAsync()}
          trigger={<Button variant="outline" disabled={busy}>Replace API key</Button>} />
      </div>
      <InlineError message={keyError} onDismiss={() => setKeyError('')} />
    </div>
  </section>;
}

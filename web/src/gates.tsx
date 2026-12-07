import { useQuery } from '@tanstack/react-query';
import { RefreshCw } from 'lucide-react';
import { useEffect, useRef, useState, type ComponentProps, type FormEvent } from 'react';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Field, FieldDescription, FieldGroup, FieldLabel, FieldLegend, FieldSet } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { cn } from '@/lib/utils';
import { ApiError, type ApiClient } from '@/lib/api/client';
import type { NativeBridge } from '@/lib/native';
import type { HostConfiguration, HostPathField } from '@/features/resources/resources';
import { BrandMark } from './BrandMark';
import { ConfirmDialog, InlineError, feedbackError, toastResult, useFeedbackMutation } from './feedback';
import { firstRunStorage, selectedFolder, storageSubfolder, type StorageDraft } from './settings-decisions';
import { WindowResizeEdges, WindowTitlebar, type DesktopWindow } from './WindowChrome';

import { passwordHint, validNewPassword } from '@/features/account/account';

export function GateLayout({ desktopWindow, className, ...props }: ComponentProps<'main'> & { desktopWindow?: DesktopWindow }) {
  return <div className={desktopWindow && 'desktop-window-frame aurora grid h-dvh grid-cols-[minmax(0,1fr)] grid-rows-[var(--topbar-height)_minmax(0,1fr)] gap-(--shell-gap)'}>
    <WindowResizeEdges desktopWindow={desktopWindow} />
    {desktopWindow && <WindowTitlebar desktopWindow={desktopWindow} />}
    <main className={cn('grid place-items-center p-8', desktopWindow ? 'min-h-0 overflow-auto' : 'min-h-dvh', className)} {...props} />
  </div>;
}

export function ServiceNotice({ className, ...props }: ComponentProps<'section'>) {
  return <section className={cn(
    'mb-3.5 grid min-h-[52px] max-w-[880px] items-center gap-3 rounded-surface bg-surface py-2.5 pr-3 pl-3.5 [box-shadow:var(--edge)]',
    className,
  )} {...props} />;
}

const invalidAccountFields = 'Enter a valid username and password.';

export function AccountGate({ create, api, onComplete, passwordChanged, desktopWindow, bridge }: {
  passwordChanged?: boolean;
  create: boolean;
  api: ApiClient;
  onComplete: () => Promise<void>;
  desktopWindow?: DesktopWindow;
  bridge?: NativeBridge;
}) {
  const title = create ? 'Create account' : 'Sign in';
  const [validationError, setValidationError] = useState('');
  const [overrideFolders, setOverrideFolders] = useState(false);
  const [storageDraft, setStorageDraft] = useState<StorageDraft>({});
  const [choosing, setChoosing] = useState(false);
  const [chooseError, setChooseError] = useState('');
  const active = useRef(false);
  const usernameField = useRef<HTMLInputElement>(null);
  const passwordField = useRef<HTMLInputElement>(null);
  const host = useQuery({
    queryKey: ['first-run-host-configuration'],
    queryFn: ({ signal }) => api.request<HostConfiguration>('/g0litellama/v1/host-configuration', { signal }),
    enabled: Boolean(bridge),
  });
  const storage = bridge && host.data && firstRunStorage(host.data, storageDraft, overrideFolders);
  const account = useFeedbackMutation({
    object: 'Account',
    success: create ? 'created.' : 'signed in.',
    failure: create ? 'creation failed.' : 'sign-in failed.',
    change: 'account',
    request: async () => {
      const path = create ? '/g0litellama/v1/account' : '/g0litellama/v1/account/login';
      const username = usernameField.current?.value;
      const body = JSON.stringify({
        username,
        password: passwordField.current?.value,
        storage: storage && Object.keys(storage.updates).length > 0 ? storage.updates : undefined,
      });
      try {
        await api.request(path, {
          method: 'POST', headers: { 'content-type': 'application/json' }, body,
        });
      } catch (cause) {
        if (create && bridge && (!(cause instanceof ApiError) || cause.status === 409)) {
          // Use the same Unicode whitespace as the account store's strings.TrimSpace.
          const expectedUsername = username?.replace(/^\p{White_Space}+|\p{White_Space}+$/gu, '');
          const configured = await api.request<{ configured?: unknown; username?: unknown }>(path, { cache: 'no-store' })
            .catch(() => undefined);
          if (expectedUsername && configured?.configured === true && configured.username === expectedUsername) return;
        }
        if (!create && cause instanceof ApiError && cause.status === 401) {
          throw new Error('Username or password is incorrect.');
        }
        if (create && cause instanceof ApiError && cause.code === 'invalid_storage_path') {
          throw new Error(feedbackError(cause, 'Check the storage paths.'));
        }
        if (create && cause instanceof ApiError && cause.status === 409) {
          throw new Error(feedbackError(cause, 'Account creation could not continue.'));
        }
        if (cause instanceof ApiError && cause.status === 400) {
          throw new Error(invalidAccountFields);
        }
        throw new Error(create ? 'Setup could not be completed. Try again.' : 'Sign-in failed. Check the service and try again.');
      }
    },
  });
  const pending = account.isPending;
  const error = validationError || account.error?.message;
  const shortPassword = validationError === passwordHint;
  const busy = pending || choosing;

  function dismissError() {
    if (account.isError) account.reset();
    setValidationError('');
  }

  useEffect(() => { usernameField.current?.focus(); }, []);
  useEffect(() => {
    if (error && !pending && (!create || error === passwordHint || error === invalidAccountFields)) passwordField.current?.focus();
  }, [create, error, pending]);

  function editFolder(field: HostPathField, value: string) {
    dismissError();
    setChooseError('');
    setStorageDraft((current) => ({ ...current, [field]: value }));
  }

  async function chooseFolder(field: HostPathField) {
    if (active.current || !bridge) return;
    active.current = true;
    setChoosing(true);
    setChooseError('');
    try {
      const choice = selectedFolder(await bridge.selectDirectory());
      if (choice !== undefined) editFolder(field, choice);
    } catch (cause) {
      setChooseError(feedbackError(cause, 'The folder picker failed.'));
    }
    active.current = false;
    setChoosing(false);
  }

  async function submit(event: FormEvent<HTMLFormElement>): Promise<void> {
    event.preventDefault();
    const password = passwordField.current;
    if (active.current || (bridge && !storage) || !password || !usernameField.current) return;

    dismissError();
    if (create && !validNewPassword(password.value)) {
      setValidationError(passwordHint);
      password.focus();
      return;
    }

    active.current = true;
    await account.mutateAsync().then(async () => {
      password.value = '';
      await onComplete();
    }, () => {
      // Keep the credentials and storage paths available for a retry.
    }).finally(() => {
      active.current = false;
    });
  }

  return (
    <GateLayout aria-labelledby="account-form-title" desktopWindow={desktopWindow}>
      <section className={cn('w-full rounded-surface border border-border bg-surface p-8 [box-shadow:var(--glass-highlight),var(--glass-drop)]',
        bridge ? 'max-w-[840px]' : 'max-w-[420px]')}>
        {!desktopWindow && <header className="flex items-center gap-2.5">
          <BrandMark />
          <strong>g0liteLLaMa</strong>
        </header>}
        <h1 id="account-form-title" className={cn('mb-[18px] font-display text-[28px] font-[650]', !desktopWindow && 'mt-6')}>{title}</h1>
        {passwordChanged && <p className="mb-3 text-secondary-text" role="status">Your password changed. Sign in with your new password.</p>}
        <form className={cn('grid gap-5', bridge ? 'grid-cols-[minmax(0,1fr)_minmax(0,1.7fr)] gap-x-8' : [
          '[&_[data-slot=button]]:bg-[#fafafa] [&_[data-slot=button]]:bg-clip-border [&_[data-slot=button]]:font-semibold [&_[data-slot=button]]:text-[#09090b]',
          '[&_[data-slot=button]]:[box-shadow:0_1px_2px_rgba(0,0,0,0.4)]',
          '[&_[data-slot=button]:hover:not(:disabled)]:bg-white [&_[data-slot=button]:hover:not(:disabled)]:[box-shadow:0_0_12px_rgba(255,255,255,0.2)]',
        ])} method="post" onSubmit={(event) => void submit(event)}>
          <FieldGroup className="gap-3.5 [&_label]:text-[13px] [&_label]:leading-[inherit] [&_label]:font-semibold [&_label]:text-secondary-text [&_[data-slot=input]]:rounded-control">
            <Field>
              <FieldLabel htmlFor="account-username">Username</FieldLabel>
              <Input id="account-username" name="username" autoComplete="username" spellCheck={false}
                required disabled={busy} ref={usernameField} onInput={dismissError} />
            </Field>
            <Field data-invalid={shortPassword || undefined}>
              <FieldLabel htmlFor="account-password">Password</FieldLabel>
              <Input id="account-password" name="password" type="password" required disabled={busy}
                autoComplete={create ? 'new-password' : 'current-password'} ref={passwordField} onInput={dismissError}
                aria-describedby={create ? 'account-password-hint' : undefined} aria-invalid={shortPassword || undefined} />
              {create && !shortPassword ? <FieldDescription id="account-password-hint" className="text-[13px] leading-[inherit] text-secondary-text">{passwordHint}</FieldDescription> : null}
              {error && (!create || shortPassword || error === invalidAccountFields) && <div
                className="[&_[role=alert]]:mt-1 [&_[role=alert]]:text-[13px] [&_[role=alert]]:text-danger"
                id={shortPassword ? 'account-password-hint' : undefined}>
                <InlineError message={error} onDismiss={dismissError} />
              </div>}
            </Field>
          </FieldGroup>
          {bridge && <FieldSet className="min-w-0 gap-3">
            <FieldLegend className="font-display font-semibold">Storage</FieldLegend>
            {storage ? <>
              <p className="text-sm text-secondary-text">
                Choose a parent folder to use its <code>{storageSubfolder}</code> subfolder, or enter an exact path.
              </p>
              {storage.rows.map(({ field, label, setting, value }) => <Field className="min-w-0 gap-1" key={field}>
                <FieldLabel htmlFor={`first-run-${field}`} className="text-secondary-text">{label} path</FieldLabel>
                <div className="flex items-center gap-2">
                  <Input id={`first-run-${field}`} className="min-w-0 flex-1 font-mono" value={value}
                    disabled={busy || setting.overrideActive} required spellCheck={false} autoComplete="off"
                    aria-describedby={setting.overrideActive ? `first-run-${field}-override` : undefined}
                    onChange={(event) => editFolder(field, event.target.value)} />
                  <Button type="button" variant="outline" aria-label={`Choose ${label.toLowerCase()}`}
                    disabled={busy || setting.overrideActive} onClick={() => void chooseFolder(field)}>Choose</Button>
                </div>
                {setting.overrideActive && <FieldDescription id={`first-run-${field}-override`}>Set at startup.</FieldDescription>}
                {field === 'applicationHome' && <Field orientation="horizontal" className="my-1 gap-2">
                  <Checkbox id="first-run-override-folders" checked={overrideFolders} disabled={busy}
                    aria-labelledby="first-run-override-folders-label" onCheckedChange={(checked) => {
                      dismissError();
                      setOverrideFolders(checked);
                    }} />
                  <FieldLabel id="first-run-override-folders-label" htmlFor="first-run-override-folders">
                    Override the other storage folders
                  </FieldLabel>
                </Field>}
              </Field>)}
              <InlineError message={chooseError} onDismiss={() => setChooseError('')} />
            </> : host.isError ? <div className="grid gap-2">
              <InlineError message="Storage paths could not be loaded." />
              <Button className="w-fit" type="button" variant="outline" onClick={() => void host.refetch()}>Retry</Button>
            </div> : <p className="text-sm text-secondary-text" role="status">Loading storage paths…</p>}
          </FieldSet>}
          {create && !shortPassword && error !== invalidAccountFields && error && <div className="col-span-full">
            <InlineError message={error} onDismiss={dismissError} />
          </div>}
          <Button className={bridge ? cn(
            'col-span-full justify-self-end bg-[#fafafa] bg-clip-border font-semibold text-[#09090b] [box-shadow:0_1px_2px_rgba(0,0,0,0.4)]',
            'hover:not(:disabled):bg-white hover:not(:disabled):[box-shadow:0_0_12px_rgba(255,255,255,0.2)]',
          ) : undefined} type="submit" size="lg" disabled={busy || Boolean(bridge && !storage)}>
            {pending ? (create ? 'Creating account…' : 'Signing in…') : title}
          </Button>
        </form>
      </section>
    </GateLayout>
  );
}

export type ServiceConnection = {
  state: 'loading' | 'online' | 'degraded' | 'offline' | 'reconnecting' | 'unauthorized' | 'fatal';
  detail: string;
};

export const connectionLabel: Record<ServiceConnection['state'], string> = {
  online: 'Connected', loading: 'Connecting', reconnecting: 'Connecting', offline: 'Offline',
  degraded: 'Server error', fatal: 'Server error', unauthorized: 'Session expired',
};

export function ServiceBanner({ connection, onRetry, onQuit }: {
  connection: ServiceConnection;
  onRetry: () => void;
  onQuit?: (() => Promise<void>) | undefined;
}) {
  const [copyError, setCopyError] = useState('');
  const [confirmQuit, setConfirmQuit] = useState(false);
  const quit = useFeedbackMutation({
    request: async () => { await onQuit?.(); },
    object: 'Application', success: 'quit requested.', failure: 'could not quit.',
  });
  const { state, detail } = connection;

  async function copyDiagnostics(): Promise<void> {
    setCopyError('');
    try {
      await navigator.clipboard.writeText(detail);
      toastResult('Diagnostics', 'copied.');
    } catch {
      setCopyError('Select the diagnostic text and copy it manually.');
      toastResult('Diagnostics', 'could not be copied.', { error: true });
    }
  }

  if (state === 'online') return null;
  const action = state === 'unauthorized' ? 'Retry session' : state === 'fatal' ? 'Reload shell' : 'Retry service';
  return (
    <ServiceNotice className={cn(
      'grid-cols-[10px_minmax(0,1fr)_auto] [--service-mark:var(--danger)]',
      'data-[state=loading]:[--service-mark:var(--accent)] data-[state=reconnecting]:[--service-mark:var(--accent)]',
      'data-[state=degraded]:[--service-mark:var(--warning)] data-[state=unauthorized]:[--service-mark:var(--warning)]',
    )} data-state={state} role="status" aria-live="polite" aria-atomic="true">
      <span className="size-[7px] rounded-[50%] bg-[var(--service-mark)] [box-shadow:0_0_0_3px_color-mix(in_srgb,var(--service-mark)_15%,transparent)]" aria-hidden="true" />
      <div>
        <strong className="block text-[calc(var(--ui-font)_-_2px)] capitalize">{connectionLabel[state]}</strong>
        <p className="mt-0.5 leading-[18px] text-secondary-text">{detail}</p>
      </div>
      {state === 'fatal' && onQuit ? (
        <div className="flex flex-wrap justify-end gap-2">
          <Button type="button" variant="outline" onClick={() => void copyDiagnostics()}>Copy diagnostics</Button>
          <ConfirmDialog open={confirmQuit} onOpenChange={setConfirmQuit} title="Quit g0liteLLaMa?"
            effect="Quitting closes the application and stops its local service." confirm="Quit"
            onConfirm={() => quit.mutateAsync()} trigger={<Button type="button" variant="outline">Quit</Button>} />
          <InlineError message={copyError} onDismiss={() => setCopyError('')} />
        </div>
      ) : state === 'loading' || state === 'reconnecting' ? null : (
        <Button type="button" variant="outline" onClick={onRetry}>
          <RefreshCw data-icon="inline-start" aria-hidden="true" />{action}
        </Button>
      )}
    </ServiceNotice>
  );
}

export function DevelopmentSessionForm({ onExchange }: { onExchange: (capability: string) => Promise<void> }) {
  const capabilityField = useRef<HTMLInputElement>(null);
  return (
    <form className="grid grid-cols-[minmax(180px,1fr)_minmax(180px,2fr)_auto] items-center gap-2 border-t border-[color:var(--hairline)] pt-2.5" method="post" onSubmit={(event) => {
      event.preventDefault();
      const field = capabilityField.current;
      if (!field) return;
      const capability = field.value.trim();
      field.value = '';
      if (capability) void onExchange(capability);
    }}>
      <label className="text-[13px] leading-[inherit] font-semibold text-secondary-text" htmlFor="development-capability">One-time development capability</label>
      <Input id="development-capability" type="password" autoComplete="off" spellCheck={false} required ref={capabilityField} />
      <Button type="submit" variant="outline">Exchange capability</Button>
    </form>
  );
}

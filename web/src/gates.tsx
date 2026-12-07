import { RefreshCw } from 'lucide-react';
import { useEffect, useRef, useState, type ComponentProps, type FormEvent } from 'react';
import { Button } from '@/components/ui/button';
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { cn } from '@/lib/utils';
import { ApiError, type ApiClient } from '@/lib/api/client';
import { BrandMark } from './BrandMark';
import { ConfirmDialog, InlineError, toastResult, useFeedbackMutation } from './feedback';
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

export function AccountGate({ create, api, onComplete, passwordChanged, desktopWindow }: {
  passwordChanged?: boolean;
  create: boolean;
  api: ApiClient;
  onComplete: () => Promise<void>;
  desktopWindow?: DesktopWindow;
}) {
  const title = create ? 'Create account' : 'Sign in';
  const [validationError, setValidationError] = useState('');
  const usernameField = useRef<HTMLInputElement>(null);
  const passwordField = useRef<HTMLInputElement>(null);
  const account = useFeedbackMutation({
    object: 'Account',
    success: create ? 'created.' : 'signed in.',
    failure: create ? 'creation failed.' : 'sign-in failed.',
    change: 'account',
    request: async () => {
      const path = create ? '/g0litellama/v1/account' : '/g0litellama/v1/account/login';
      const body = JSON.stringify({ username: usernameField.current?.value, password: passwordField.current?.value });
      try {
        await api.request(path, {
          method: 'POST', headers: { 'content-type': 'application/json' }, body,
        });
      } catch (cause) {
        if (!create && cause instanceof ApiError && cause.status === 401) {
          throw new Error('Username or password is incorrect.');
        }
        if (cause instanceof ApiError && cause.status === 400) {
          throw new Error('Enter a valid username and password.');
        }
        throw new Error(create ? 'The account could not be created.' : 'Sign-in failed. Check the service and try again.');
      }
    },
  });
  const pending = account.isPending;
  const error = validationError || account.error?.message;
  const shortPassword = validationError === passwordHint;

  function dismissError() {
    if (account.isError) account.reset();
    setValidationError('');
  }

  useEffect(() => { usernameField.current?.focus(); }, []);
  useEffect(() => {
    if (error && !pending) passwordField.current?.focus();
  }, [error, pending]);

  async function submit(event: FormEvent<HTMLFormElement>): Promise<void> {
    event.preventDefault();
    const password = passwordField.current;
    if (pending || !password || !usernameField.current) return;

    dismissError();
    if (create && !validNewPassword(password.value)) {
      setValidationError(passwordHint);
      password.focus();
      return;
    }

    await account.mutateAsync().then(async () => {
      password.value = '';
      await onComplete();
    }, () => {
      // The mutation displays the error. Keep both fields available for a retry.
    });
  }

  return (
    <GateLayout aria-labelledby="account-form-title" desktopWindow={desktopWindow}>
      <section className="w-full max-w-[420px] rounded-surface border border-border bg-surface p-8 [box-shadow:var(--glass-highlight),var(--glass-drop)]">
        {!desktopWindow && <header className="flex items-center gap-2.5">
          <BrandMark />
          <strong>g0liteLLaMa</strong>
        </header>}
        <h1 id="account-form-title" className={cn('mb-[18px] font-display text-[28px] font-[650]', !desktopWindow && 'mt-6')}>{title}</h1>
        {passwordChanged && <p className="mb-3 text-secondary-text" role="status">Your password changed. Sign in with your new password.</p>}
        <form className={cn(
          'grid gap-5',
          '[&_[data-slot=button]]:bg-[#fafafa] [&_[data-slot=button]]:bg-clip-border [&_[data-slot=button]]:font-semibold [&_[data-slot=button]]:text-[#09090b]',
          '[&_[data-slot=button]]:[box-shadow:0_1px_2px_rgba(0,0,0,0.4)]',
          '[&_[data-slot=button]:hover:not(:disabled)]:bg-white [&_[data-slot=button]:hover:not(:disabled)]:[box-shadow:0_0_12px_rgba(255,255,255,0.2)]',
        )} method="post" onSubmit={(event) => void submit(event)}>
          <FieldGroup className="gap-3.5 [&_label]:text-[13px] [&_label]:leading-[inherit] [&_label]:font-semibold [&_label]:text-secondary-text [&_[data-slot=input]]:rounded-control">
            <Field>
              <FieldLabel htmlFor="account-username">Username</FieldLabel>
              <Input id="account-username" name="username" autoComplete="username" spellCheck={false}
                required disabled={pending} ref={usernameField} onInput={dismissError} />
            </Field>
            <Field data-invalid={shortPassword || undefined}>
              <FieldLabel htmlFor="account-password">Password</FieldLabel>
              <Input id="account-password" name="password" type="password" required disabled={pending}
                autoComplete={create ? 'new-password' : 'current-password'} ref={passwordField} onInput={dismissError}
                aria-describedby={create ? 'account-password-hint' : undefined} aria-invalid={shortPassword || undefined} />
              {create && !shortPassword ? <FieldDescription id="account-password-hint" className="text-[13px] leading-[inherit] text-secondary-text">{passwordHint}</FieldDescription> : null}
              {error && <div className="[&_[role=alert]]:mt-1 [&_[role=alert]]:text-[13px] [&_[role=alert]]:text-danger" id={shortPassword ? 'account-password-hint' : undefined}>
                <InlineError message={error} onDismiss={dismissError} />
              </div>}
            </Field>
          </FieldGroup>
          <Button type="submit" size="lg" disabled={pending}>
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

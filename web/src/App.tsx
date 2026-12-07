import { useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { useEffect, useEffectEvent, useRef, useState } from 'react';
import { useLocation, useNavigate } from 'react-router';
import { Button } from '@/components/ui/button';
import { ApiError, createApiClient } from '@/lib/api/client';
import { createNativeBridge } from '@/lib/native';
import { establishNativeSession, isNativeSession } from '@/lib/session';
import { signOutAccount } from '@/features/account/account';
import { setupState } from './setup-decisions';
import { useActivityPanel } from './Activity';
import { Frame } from './Frame';
import { isOwnChatAction } from './chat-store';
import { toastResult, useTrackedTaskNotices } from './feedback';
import { AccountGate, DevelopmentSessionForm, GateLayout, ServiceBanner, ServiceNotice, type ServiceConnection } from './gates';
import { useRuntimeCheckNotices } from './LibraryFeedback';
import { createQueries, readServiceHealth, readSessionAccount, retryFailedStartupReads, useSessionEvents } from './queries';
import { useDesktopWindow } from './WindowChrome';

const serviceOrigin = (import.meta.env.DEV ? import.meta.env.VITE_G0LITELLAMA_ORIGIN ?? '' : '').replace(/\/$/, '');
const baseOrigin = serviceOrigin || window.location.origin;
const apiAddress = new URL('/v1', baseOrigin).href;
const initialNativeDesktop = isNativeSession(baseOrigin);
const nativeBootstrap = establishNativeSession(baseOrigin).then((desktop) => ({ desktop }), () => undefined);
const sessionClient = createApiClient({ baseOrigin });
const sessionQueries = createQueries(sessionClient);
const nativeBridge = createNativeBridge({ client: sessionClient });
const signedOutKey = 'g0litellama.account.signed-out';
const passwordChangedKey = 'g0litellama.account.password-changed';

let reloading = false;
function endWorkspaceSession(): void {
  if (reloading) return;
  reloading = true;
  window.location.reload();
}

const workspaceFetch: typeof fetch = async (input, init) => {
  const response = await fetch(input, init);
  if (response.status === 401) endWorkspaceSession();
  return response;
};
const workspaceClient = createApiClient({ baseOrigin, fetch: workspaceFetch });
const workspaceQueries = createQueries(workspaceClient);

const loading: ServiceConnection = { state: 'loading', detail: 'Checking the local core.' };
type Gate = 'service' | 'workspace-pending' | 'workspace' | 'create' | 'login';

async function readCore(
  queryClient: QueryClient,
  desktop: boolean,
  allowTrustedLogin: boolean,
  onAuthenticated: () => void,
): Promise<ServiceConnection | 'unconfigured'> {
  try {
    const account = await readSessionAccount(queryClient, sessionQueries).catch(async (error: unknown) => {
      if (!allowTrustedLogin || !(error instanceof ApiError) || error.code !== 'trusted_login_required') throw error;
      await sessionClient.request<void>('/g0litellama/v1/account/trusted-login', { method: 'POST' });
      return readSessionAccount(queryClient, sessionQueries);
    });
    if (account?.configured === false && desktop) return 'unconfigured';
    if (account?.configured !== true || typeof account.username !== 'string' || account.username === '') {
      return { state: 'fatal', detail: 'The core returned an invalid account response. Reload the shell or restart the core.' };
    }
    onAuthenticated();

    const health = await readServiceHealth(queryClient, sessionQueries);
    if (health?.ok !== true) {
      return {
        state: 'fatal',
        detail: desktop
          ? 'Health response was invalid. Reload the shell or restart the desktop companion.'
          : 'Health response was invalid. Reload the page or restart the core.',
      };
    }
    return {
      state: 'online',
      detail: desktop ? 'Authenticated same-origin service connected.' : 'Local core connected.',
    };
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) {
      return { state: 'unauthorized', detail: 'Desktop session expired. Retry after the companion restores access.' };
    }
    if (error instanceof ApiError && error.status >= 500) {
      return { state: 'degraded', detail: `Service responded with HTTP ${error.status}. Retry when local recovery completes.` };
    }
    if (error instanceof ApiError) {
      return { state: 'fatal', detail: 'Service returned an invalid response. Reload the shell or restart the core.' };
    }
    return { state: 'offline', detail: 'Local service cannot be reached. Automatic reconnect is scheduled.' };
  }
}

async function signOut(): Promise<void> {
  try {
    await signOutAccount(workspaceClient);
    sessionStorage.setItem(signedOutKey, 'true');
    endWorkspaceSession();
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) return;
    throw new Error('Sign-out failed. Try again.');
  }
}

export function App() {
  const queryClient = useQueryClient();
  const desktopWindow = useDesktopWindow();
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const [passwordChanged] = useState(() => sessionStorage.getItem(passwordChangedKey) === 'true');
  const [signedOut] = useState(() => sessionStorage.getItem(signedOutKey) === 'true');
  const [gate, setGate] = useState<Gate>('service');
  const [signInRedirect, setSignInRedirect] = useState(false);
  const [connection, setConnection] = useState(loading);
  const [nativeDesktop, setNativeDesktop] = useState(initialNativeDesktop);
  const probing = useRef(false);
  const probeFailures = useRef(0);
  const workspaceStarted = gate === 'workspace';
  const inWorkspace = workspaceStarted || gate === 'workspace-pending';
  const awaitingRoot = signInRedirect && pathname !== '/';
  if (signInRedirect && !awaitingRoot) setSignInRedirect(false);

  async function probeService(reconnecting: boolean, desktop = nativeDesktop): Promise<ServiceConnection | undefined> {
    if (probing.current || reloading) return;
    probing.current = true;
    setConnection(reconnecting ? {
      state: 'reconnecting',
      detail: desktop ? 'Re-establishing the local session.' : loading.detail,
    } : loading);
    let authenticated = inWorkspace;
    const allowTrustedLogin = !desktop && !inWorkspace && !signedOut && !passwordChanged;
    const result = await readCore(queryClient, desktop, allowTrustedLogin, () => {
      if (authenticated) return;
      authenticated = true;
      setGate('workspace-pending');
    }).finally(() => { probing.current = false; });
    if (result === 'unconfigured') {
      if (inWorkspace) endWorkspaceSession();
      else setGate('create');
      return;
    }
    if (result.state === 'unauthorized') {
      if (authenticated) { endWorkspaceSession(); return; }
      if (!desktop) { setGate('login'); return; }
    }
    probeFailures.current = result.state === 'offline' || result.state === 'degraded'
      ? probeFailures.current + 1 : 0;
    setConnection(result);
    if (result.state === 'online') {
      setGate('workspace');
      void retryFailedStartupReads(queryClient);
    }
    return result;
  }

  const initializeConnection = useEffectEvent((result: Awaited<typeof nativeBootstrap>) => {
    if (result === undefined) {
      setConnection({ state: 'fatal', detail: 'The desktop session could not be established. Restart the desktop shell.' });
      return;
    }
    setNativeDesktop(result.desktop);
    void probeService(false, result.desktop);
  });
  useEffect(() => {
    let active = true;
    void nativeBootstrap.then((result) => {
      if (active) initializeConnection(result);
    });
    return () => { active = false; };
  }, []);

  useEffect(() => {
    if (sessionStorage.getItem(signedOutKey) !== 'true') return;
    sessionStorage.removeItem(signedOutKey);
    toastResult('Account', 'signed out.');
  }, []);

  const retryConnection = useEffectEvent(() => void probeService(true));
  // A failed probe can publish offline again without rendering reconnecting.
  useEffect(() => {
    if (connection.state !== 'offline' && connection.state !== 'degraded') return;
    const delay = Math.min(30_000, 1_000 * 2 ** (probeFailures.current - 1));
    const timer = window.setTimeout(() => retryConnection(), delay);
    return () => window.clearTimeout(timer);
  }, [connection]);

  useEffect(() => {
    if (!inWorkspace) return;
    const onPageShow = (event: PageTransitionEvent) => {
      if (event.persisted) endWorkspaceSession();
    };
    window.addEventListener('pageshow', onPageShow);
    return () => window.removeEventListener('pageshow', onPageShow);
  }, [inWorkspace]);

  useQuery({ ...workspaceQueries.health, enabled: workspaceStarted });
  const { tasks, events, eventConnected, logConnected, snapshotReady, snapshotError, retrySnapshot, selectedRoutes } = useSessionEvents({
    api: workspaceClient,
    baseOrigin,
    fetcher: workspaceFetch,
    enabled: workspaceStarted,
    nativeReplay: nativeDesktop && /Mac/.test(navigator.platform),
    isOwnChatAction,
    onLog: (entry) => useActivityPanel.getState().appendLog(entry),
    onDisconnect: () => {
      if (connection.state === 'online') void probeService(true);
    },
  });
  useTrackedTaskNotices(tasks);
  useQuery({ ...workspaceQueries.status, enabled: snapshotReady });
  const models = useQuery({ ...workspaceQueries.models, enabled: snapshotReady });
  const runners = useQuery({ ...workspaceQueries.runners, enabled: snapshotReady });
  const runtimeInstalls = useQuery({ ...workspaceQueries.runtimeInstalls, enabled: snapshotReady });
  useRuntimeCheckNotices(inWorkspace ? runtimeInstalls.data?.candidates : undefined);

  async function completeSignIn(): Promise<void> {
    sessionStorage.removeItem(passwordChangedKey);
    if (pathname !== '/') {
      setSignInRedirect(true);
      void navigate('/', { replace: true });
    }
    setGate('service');
    await probeService(false);
  }

  async function exchangeCapability(capability: string): Promise<void> {
    setConnection({ state: 'loading', detail: 'Exchanging the one-time development capability.' });
    await sessionClient.request<void>('/g0litellama/v1/desktop/session', {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ capability }),
    }).then(async () => { await probeService(true); }, (error: unknown) => {
      setConnection(error instanceof ApiError && error.status === 401 ? {
        state: 'unauthorized', detail: 'Capability was rejected or expired. Restart the desktop service for a fresh value.',
      } : {
        state: 'fatal', detail: 'Development session exchange failed. Check the configured service origin.',
      });
    });
  }

  async function checkConnection(): Promise<void> {
    const result = await probeService(true);
    if (!result) return;
    if (result.state === 'online') toastResult('Connection', 'checked.');
    else toastResult('Connection', 'check failed.', { error: true });
  }

  const serviceBanner = (
    <ServiceBanner
      connection={connection}
      onRetry={() => connection.state === 'fatal' ? window.location.reload() : void checkConnection()}
      onQuit={nativeDesktop ? nativeBridge.quitApplication : undefined}
    />
  );

  if (gate === 'create' || gate === 'login') {
    return <AccountGate key={gate} create={gate === 'create'} api={sessionClient} onComplete={completeSignIn}
      passwordChanged={gate === 'login' && passwordChanged} desktopWindow={desktopWindow}
      bridge={gate === 'create' && nativeDesktop ? nativeBridge : undefined} />;
  }
  // The router can commit the redirect after the account probe settles.
  if (!inWorkspace || awaitingRoot) {
    return (
      <GateLayout aria-label="Service connection" desktopWindow={desktopWindow}>
        <div className="w-full max-w-2xl">
          {serviceBanner}
          {import.meta.env.DEV && serviceOrigin !== '' && connection.state === 'unauthorized'
            ? <DevelopmentSessionForm onExchange={exchangeCapability} /> : null}
        </div>
      </GateLayout>
    );
  }

  const { open: setupOpen, incomplete: setupIncomplete } = setupState(
    models.data?.models, runners.data?.runners, runtimeInstalls.data?.candidates, tasks,
  );
  const setupLanding = !nativeDesktop && !runners.data
    ? null
    : runners.data?.serviceMode ? false : setupIncomplete;
  const setupError = setupOpen === null && (snapshotError || models.isError || runners.isError || runtimeInstalls.isError);

  function retrySetupChecks(): void {
    if (snapshotError) {
      void retrySnapshot();
      return;
    }
    void Promise.all([models.refetch(), runners.refetch(), runtimeInstalls.refetch()]);
  }

  return (
    <Frame
      api={workspaceClient}
      baseOrigin={baseOrigin}
      apiAddress={apiAddress}
      connectionState={connection.state}
      connectionDetail={connection.detail}
      eventConnected={eventConnected}
      logConnected={logConnected}
      onCheckConnection={() => void checkConnection()}
      onSignOut={nativeDesktop ? undefined : signOut}
      onPasswordChanged={() => {
        if (nativeDesktop) return;
        sessionStorage.setItem(passwordChangedKey, 'true');
        endWorkspaceSession();
      }}
      nativeBridge={nativeDesktop ? nativeBridge : undefined}
      desktopWindow={desktopWindow}
      tasks={tasks}
      snapshotReady={snapshotReady}
      events={events}
      runners={runners.data}
      runnersError={runners.error}
      selectedRoutes={selectedRoutes}
      setupOpen={setupOpen}
      setupIncomplete={setupLanding}
    >
      {serviceBanner}
      {setupError ? (
        <ServiceNotice className="grid-cols-[minmax(0,1fr)_auto]" role="alert">
          <p className="leading-[18px] text-secondary-text">Setup checks could not be loaded.</p>
          <Button variant="outline" type="button" onClick={retrySetupChecks}>Retry setup checks</Button>
        </ServiceNotice>
      ) : null}
    </Frame>
  );
}

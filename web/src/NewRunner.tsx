import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { BaseUIEvent } from '@base-ui/react/types';
import { useEffect, useEffectEvent, useId, useRef, useState, type KeyboardEvent } from 'react';
import { ArrowLeft, ChevronDown } from 'lucide-react';
import {
  applicableLaunchOptions,
  createLaunchAPI,
  filterLaunchOptions,
  isStaleLaunchPlan,
  updateLaunchOption,
  updateLaunchOptionDefault,
  type LaunchOption,
  type LaunchPlan,
  type LaunchRole,
  type LaunchSelection,
} from '@/features/launch/launch';
import { downloadModel, installRuntime, modelStates, modelTaskPath, modelVerificationWarning, runtimeTaskPath } from '@/features/resources/resources';
import { operationLogSource, runtimeCheckFailure } from '@/features/system/system';
import { ApiError, type ApiClient } from '@/lib/api/client';
import { Badge } from '@/components/ui/badge';
import { Button, buttonVariants } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible';
import { Field, FieldGroup, FieldLabel, FieldLegend, FieldSet } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group';
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { cn } from '@/lib/utils';
import { InlineError, TaskButton, TaskProgress, feedbackError, toastResult, useFeedbackMutation, useTaskProgress } from './feedback';
import {
  applyLaunchPreset,
  canPlanLaunch,
  discardNewRunner,
  editNewRunner,
  editNewRunnerContext,
  launchBackends,
  launchContextPatch,
  launchModels,
  launchPortRecovery,
  launchResponseMatchesRunner,
  launchRouteChoice,
  launchRuntimeOffersRole,
  launchVariantReady,
  orderLaunchModels,
  recommendedLaunchRuntime,
  resolveLaunchDraft,
  shouldRouteLaunchedRunner,
  useNewRunnerDraft,
} from './new-runner-draft';
import { useReturnFromNewRunner } from './new-runner-navigation';
import { createQueries, readRunnerQueryState, refreshAfterLocalChange } from './queries';
import { routeRunner, runnerRoleLabel, runnerRoles } from '@/features/runners/runners';
import { useLaunchPlan } from './use-launch-plan';

interface LaunchRequest {
  plan: LaunchPlan;
  role: LaunchRole;
  route: boolean;
}

const contextDefaults = {
  variant: undefined, device: undefined, offloadMode: undefined, optionOverrides: undefined, removedDefaults: undefined,
};

function keepModelArrowsOnRadios(event: BaseUIEvent<KeyboardEvent>) {
  if (event.key.startsWith('Arrow') && event.target instanceof Element && !event.target.closest('[role="radio"]')) {
    event.preventBaseUIHandler();
  }
}

interface SelectOption {
  value: string;
  label: string;
  disabled?: boolean;
  title?: string;
}

function SelectField({ label, value, onChange, options, title, disabled, hideLabel }: {
  label: string; value: string; onChange: (value: string) => void; options: SelectOption[]; title?: string;
  disabled?: boolean; hideLabel?: boolean;
}) {
  const id = useId();
  return (
    <Field>
      <FieldLabel htmlFor={id} className={hideLabel ? 'sr-only' : undefined}>{label}</FieldLabel>
      <Select items={options} value={value} disabled={disabled} onValueChange={(next) => { if (next !== null && next !== value) onChange(next); }}>
        <SelectTrigger id={id} aria-label={label} title={title} className="min-w-0 max-w-full py-1 pr-2.5">
          <SelectValue className="min-w-0 truncate" />
        </SelectTrigger>
        <SelectContent alignItemWithTrigger={false}>
          <SelectGroup>
            {options.map((item) => <SelectItem key={item.value} value={item.value} title={item.title} disabled={item.disabled}>
              {item.label}
            </SelectItem>)}
          </SelectGroup>
        </SelectContent>
      </Select>
    </Field>
  );
}

function AdvancedOptions({ options, selection, filter, onFilter, onChange, disabled, open, onOpenChange }: {
  options: LaunchOption[]; selection: LaunchSelection; filter: string; onFilter: (value: string) => void;
  onChange: (patch: Partial<LaunchSelection>, delay?: number) => void; disabled: boolean;
  open: boolean; onOpenChange: (open: boolean) => void;
}) {
  const visible = filterLaunchOptions(options, filter);
  if (!selection.backend) return <Button variant="outline" disabled>Advanced options</Button>;
  return (
    <Collapsible open={open} onOpenChange={onOpenChange} className="rounded-surface border border-border p-2">
      <CollapsibleTrigger
        className={cn(buttonVariants({ variant: 'ghost' }), 'group w-full cursor-pointer justify-between')}>
        Advanced options
        <ChevronDown className="group-data-[panel-open]:rotate-180" data-icon="inline-end" aria-hidden="true" />
      </CollapsibleTrigger>
      <CollapsibleContent hiddenUntilFound className="grid gap-3 data-open:mt-3">
        {options.length > 3 && <Input aria-label="Filter advanced options" placeholder="Filter flags…" disabled={disabled}
          value={filter} onChange={(event) => onFilter(event.currentTarget.value)} />}
        <span role="status" className="sr-only">{visible.length} of {options.length} options shown.</span>
        {visible.map((option) => {
          const value = selection.optionOverrides[option.id] ?? '';
          const set = (next: string | boolean, delay?: number) => onChange(updateLaunchOption(selection, option, next), delay);
          const remove = (removed: boolean) => onChange(updateLaunchOptionDefault(selection, option, removed));
          const media = option.id === 'vision-on-cpu' || option.id === 'audio-on-cpu';
          return (
            <div key={option.id} className="grid gap-2 rounded-md border bg-muted p-3">
              <div className="flex flex-wrap justify-between gap-1">
                <code>{option.long || option.short || option.id}</code>
                {option.defaultText && <span className="text-xs text-secondary-text">Default {option.defaultText}</span>}
              </div>
              {media ? <label className="flex items-center gap-2">
                <Checkbox className="size-[13px]" aria-label={option.description} disabled={disabled}
                  checked={['true', 'on', '1'].includes(value.trim().toLowerCase())} onCheckedChange={(checked) => set(checked)} />{option.description}
              </label> : <>
                <p className="text-secondary-text">{option.description}</p>
                {option.kind === 'bool' || option.kind === 'enum' ?
                  <SelectField hideLabel label={option.id} value={value} disabled={disabled} onChange={set}
                    options={[{ value: '', label: 'Use default' }, ...(option.kind === 'bool'
                      ? [{ value: 'true', label: 'On' }, { value: 'false', label: 'Off' }]
                      : option.enums.map((choice) => ({ value: choice, label: choice })))]} /> :
                  <Input type={option.kind === 'int' ? 'number' : 'text'} aria-label={option.id}
                    placeholder={option.defaultText || 'Use default'} value={value} disabled={disabled}
                    onChange={(event) => set(event.currentTarget.value, 300)} />}
              </>}
              {!!option.defaultText && selection.runtime === 'llamacpp' && <label className="flex items-center gap-2">
                <Checkbox className="size-[13px]" aria-label={`Remove catalog default for ${option.long || option.short || option.id}`}
                  disabled={disabled} checked={selection.removedDefaults.includes(option.id)} onCheckedChange={remove} />Remove catalog default
              </label>}
            </div>
          );
        })}
        {visible.length === 0 && <p className="text-secondary-text">{options.length ? 'No options match the filter.' : 'No advanced options.'}</p>}
      </CollapsibleContent>
    </Collapsible>
  );
}

export function NewRunner({ api, active }: { api: ApiClient; active: boolean }) {
  const draft = useNewRunnerDraft();
  const queryClient = useQueryClient();
  const returnFromNewRunner = useReturnFromNewRunner();
  const queries = createQueries(api);
  const discoveryQuery = useQuery({ ...queries.discovery, enabled: active });
  const modelsQuery = useQuery({ ...queries.models, enabled: active });
  const runtimeQuery = useQuery({ ...queries.runtimeInstalls, enabled: active, select: ({ candidates }) => candidates });
  const runnersQuery = useQuery({ ...queries.runners, enabled: active });
  const refreshDiscovery = useEffectEvent(() => {
    void discoveryQuery.refetch({ cancelRefetch: false });
    void modelsQuery.refetch({ cancelRefetch: false });
  });
  useEffect(() => {
    if (active) refreshDiscovery();
  }, [active]);
  const selectedRoutes = useQuery({ ...queries.tasks, enabled: false, select: (state) => state.selectedRoutes }).data;
  const discovery = active ? discoveryQuery.data : undefined;
  const recommendedModels = modelsQuery.data?.defaultSetupModelIDs ?? [];
  const models = discovery ? launchModels(discovery, modelsQuery.data?.models) : [];
  const candidates = runtimeQuery.data ?? [];
  const effectiveDraft = active && discovery && draft.pendingPreset && !modelsQuery.isPending && !runtimeQuery.isPending
    ? applyLaunchPreset(discovery, models, candidates, draft) : draft;
  const selection = discovery ? resolveLaunchDraft(discovery, models, candidates, effectiveDraft) : undefined;
  useEffect(() => {
    if (draft === effectiveDraft) return;
    useNewRunnerDraft.setState((current) => current === draft ? effectiveDraft : current);
  }, [draft, effectiveDraft]);
  const runtime = discovery?.runtimes.find((item) => item.id === selection?.runtime);
  const recommendedCandidate = recommendedLaunchRuntime(candidates, selection?.runtime ?? '');
  const runtimeCandidates = candidates.filter((item) => item.kind === selection?.runtime);
  const [packageKey, setPackageKey] = useState('');
  const selectedPackage = runtimeCandidates.find(({ key }) => key === packageKey) ?? recommendedCandidate ?? runtimeCandidates[0];
  const runtimeCheckError = selectedPackage && runtimeCheckFailure(selectedPackage);
  const route = selection && launchRouteChoice(selection.role, runnersQuery.data, selectedRoutes, effectiveDraft.route);

  const [filter, setFilter] = useState('');
  const [advancedOpen, setAdvancedOpen] = useState(false);
  const [inlineError, setInlineError] = useState<string>();
  const [dismissedPlanError, setDismissedPlanError] = useState<string>();
  const [skippedPort, setSkippedPort] = useState<number>();
  const [staleRecoveryId, setStaleRecoveryId] = useState<string>();
  const model = models.find((item) => item.id === selection?.modelId);
  const verificationWarning = modelVerificationWarning(model);
  const plannedSelection = active && discovery && selection && model?.state === 'present' && canPlanLaunch(discovery, selection)
    ? selection : undefined;
  const planning = useLaunchPlan(api, plannedSelection, draft.planDelay);
  const plan = planning.plan;
  const { port: blockedPort, fallback, visible: showRecovery } = launchPortRecovery(plan, planning.recovery?.port, skippedPort);
  const recoveryQuery = useQuery({
    ...queries.recovery,
    enabled: active && !!blockedPort && !planning.recovery,
  });
  const recovery = planning.recovery ?? recoveryQuery.data?.find((candidate) => candidate.port === blockedPort);
  const recoveryMutation = useFeedbackMutation({
    request: (confirmationId: string) => createLaunchAPI(api).recover(confirmationId),
    object: 'Port recovery',
    success: 'completed.',
    failure: 'failed.',
    change: 'recover',
  });
  const saveProfile = useFeedbackMutation({
    request: (selected: LaunchSelection) => createLaunchAPI(api).saveProfile(selected),
    object: 'Launch default',
    success: 'saved.',
    failure: 'could not be saved.',
    change: 'launchProfile',
  });
  const resetProfile = useFeedbackMutation({
    request: (selected: LaunchSelection) => createLaunchAPI(api).resetProfile(selected),
    object: 'Launch default',
    success: 'reset.',
    failure: 'could not be reset.',
    change: 'launchProfile',
  });

  const launchMutation = useMutation({
    networkMode: 'always',
    mutationFn: async ({ plan, route, role }: LaunchRequest) => {
      const mutation = await createLaunchAPI(api).launch(plan.id);
      if (!launchResponseMatchesRunner(mutation, plan.spec.id)) {
        throw new Error('The launch response did not match the planned runner. Review the refreshed plan before retrying.');
      }
      return { ...mutation, planId: plan.id, route, role };
    },
    onSuccess: ({ runnerId }) => toastResult(`Runner ${runnerId}`, 'launch accepted.'),
    onError: (error, request) => {
      const detail = isStaleLaunchPlan(error)
        ? 'The launch plan expired or changed. Review the refreshed plan before retrying.'
        : feedbackError(error, 'Runner launch failed.');
      setInlineError(detail);
      toastResult(`Runner ${request.plan.spec.id}`, 'launch failed.', { error: true, detail });
      planning.refresh();
    },
  });
  const launched = launchMutation.data;
  const task = useTaskProgress(launched?.taskId, api, launched
    ? { kind: 'runnerStart', statePath: `runners.${launched.runnerId}.start` } : undefined);
  const launching = useRef(false);
  const reportedTask = useRef<string>(undefined);
  const activeTask = launched !== undefined && task.state !== 'failed' && task.state !== 'cancelled';
  const busy = launchMutation.isPending || activeTask;
  const busyConfig = busy || saveProfile.isPending || resetProfile.isPending || recoveryMutation.isPending;

  function resetDraftState() {
    discardNewRunner();
    setPackageKey('');
    setFilter('');
    setAdvancedOpen(false);
    setInlineError(undefined);
    setDismissedPlanError(undefined);
    setSkippedPort(undefined);
    launchMutation.reset();
    saveProfile.reset();
    resetProfile.reset();
    recoveryMutation.reset();
  }

  const returnAfterLaunch = useEffectEvent((href: string) => {
    if (active) returnFromNewRunner(href);
  });
  const settle = useEffectEvent(async () => {
    if (launched === undefined || reportedTask.current === launched.taskId) return;
    if (task.state !== 'completed' && task.state !== 'failed' && task.state !== 'cancelled') return;
    reportedTask.current = launched.taskId;
    const object = `Runner ${launched.runnerId}`;
    if (task.state !== 'completed') {
      setInlineError(feedbackError(new Error(task.message), `Launch ${task.state}.`));
      toastResult(object, `launch ${task.state}.`, { error: task.state === 'failed', detail: task.message });
      planning.refresh();
      return;
    }
    const search = `?${new URLSearchParams({ runner: launched.runnerId })}`;
    const href = `/${search}`;
    await refreshAfterLocalChange(queryClient, 'runner');
    const runnerState = readRunnerQueryState(queryClient);
    if (shouldRouteLaunchedRunner(launched.route, launched.runnerId, runnerState?.data?.routes[launched.role])) {
      const role = runnerRoleLabel(launched.role);
      let detail = 'The current route could not be verified. Set the route from Runners.';
      if (runnerState?.status === 'success') {
        try {
          await routeRunner(api, launched.runnerId, launched.role);
          await refreshAfterLocalChange(queryClient, 'runner');
          detail = '';
        } catch (error) {
          detail = feedbackError(error, 'Set the route from Runners.');
        }
      }
      if (detail) {
        toastResult(object, `could not be set as ${role} route.`, {
          error: true, detail, link: { href, label: 'Open runner' },
        });
      } else {
        toastResult(object, `set as ${role} route.`);
      }
    }
    resetDraftState();
    planning.refresh();
    toastResult(object, 'launched.', { link: { href, label: 'Open runner' } });
    returnAfterLaunch(href);
  });
  useEffect(() => {
    if (task.state !== 'completed' && task.state !== 'failed' && task.state !== 'cancelled') return;
    const timer = window.setTimeout(() => void settle(), 0);
    return () => window.clearTimeout(timer);
  }, [launched?.taskId, task.state]);

  function change(patch: Partial<LaunchSelection>, delay = 0) {
    setInlineError(undefined);
    setDismissedPlanError(undefined);
    recoveryMutation.reset();
    setSkippedPort(undefined);
    if (patch.runtime && patch.runtime !== selection?.runtime) setAdvancedOpen(false);
    if (discovery && ('runtime' in patch || 'role' in patch || 'modelId' in patch)) {
      editNewRunnerContext(discovery, models, candidates, patch);
    } else {
      editNewRunner(patch, delay);
    }
  }

  function chooseAnotherPort() {
    if (fallback !== undefined) {
      recoveryMutation.reset();
      setSkippedPort(blockedPort);
      toastResult('Launch plan', `kept port ${fallback}.`);
      return;
    }
    change({ portAuto: true, port: 0 });
    setSkippedPort(blockedPort);
    planning.refresh();
    toastResult('Launch plan', 'will use an available port.');
  }

  function freePort(confirmationId: string) {
    recoveryMutation.mutate(confirmationId, {
      onSuccess: planning.refresh,
      onError: (error) => {
        if (!(error instanceof ApiError) ||
            (error.code !== 'recovery_confirmation_stale' && error.code !== 'recovery_confirmation_not_found')) return;
        setStaleRecoveryId(confirmationId);
        void refreshAfterLocalChange(queryClient, 'recover');
        planning.refresh();
      },
    });
  }

  async function copyCommand() {
    if (!plan?.displayCommand) return;
    try {
      await navigator.clipboard.writeText(plan.displayCommand);
      toastResult('Launch command', 'copied.');
    } catch (error) {
      const detail = feedbackError(error, 'Select the command and copy it manually.');
      setInlineError(detail);
      toastResult('Launch command', 'could not be copied.', { error: true, detail });
    }
  }

  async function submitLaunch() {
    if (!plan?.id || !selection || !route || busyConfig || launching.current || showRecovery || plan.blockers.length) return;
    if (Date.parse(plan.expiresAt) <= Date.now()) {
      planning.refresh();
      return;
    }
    launching.current = true;
    setInlineError(undefined);
    await launchMutation.mutateAsync({ plan, role: selection.role, route: route.checked }).catch(() => undefined);
    launching.current = false;
  }

  const profileError = saveProfile.isError ? feedbackError(saveProfile.error, 'Save default failed.')
    : resetProfile.isError ? feedbackError(resetProfile.error, 'Reset default failed.') : undefined;
  const recoverError = recoveryMutation.isError ? feedbackError(recoveryMutation.error, 'Port recovery failed.') : undefined;
  const initialError = discoveryQuery.error ?? modelsQuery.error ?? runtimeQuery.error;
  const profileBusy = saveProfile.isPending || resetProfile.isPending;
  const readyPlan = !!plan?.id && plan.id !== launched?.planId && !plan.blockers.length && !showRecovery;
  const variant = discovery?.variants.find((item) => item.name === selection?.variant);
  const variants = discovery?.variants.filter((item) => item.backend === selection?.backend) ?? [];
  const activeDevice = variant?.devices.find((item) => (item.target || item.id) === selection?.device);
  const roleModels = models.filter((item) => item.role === selection?.role);
  const backends = discovery && selection ? launchBackends(discovery, selection.runtime) : [];
  const options = discovery && selection
    ? applicableLaunchOptions(discovery.options, selection, discovery.models.find((item) => item.id === selection.modelId)) : [];

  if (!active) return null;

  return (
    <section aria-labelledby="workspace-heading" className="grid gap-3">
      <Button variant="ghost" size="sm" className="justify-self-start" onClick={() => returnFromNewRunner()}>
        <ArrowLeft data-icon="inline-start" aria-hidden="true" />Back
      </Button>
      {initialError && <div className="mb-4 flex flex-wrap items-start gap-2">
        <InlineError message={feedbackError(initialError, 'Launch discovery failed.')} />
        <Button variant="outline" size="sm" onClick={() => {
          void discoveryQuery.refetch();
          void modelsQuery.refetch();
          void runtimeQuery.refetch();
        }}>Retry discovery</Button>
      </div>}
      {!selection && !initialError && <p role="status" className="text-secondary-text">Discovering runtimes and models…</p>}
      {selection && discovery && (
        <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1.15fr)] items-start gap-4">
          <FieldSet className="glass-card min-w-0 rounded-lg p-4 has-[>[data-slot=radio-group]]:gap-4">
            <FieldLegend className="sr-only">Model</FieldLegend>
            <h2 className="font-display text-lg font-medium">Model</h2>
            <SelectField label="Role" value={selection.role} disabled={busyConfig}
              options={runnerRoles.map((role) => ({ value: role, label: runnerRoleLabel(role) }))} onChange={(role) => {
              change(launchContextPatch(discovery, models, selection, { role: role as LaunchRole }));
              useNewRunnerDraft.setState({ route: undefined });
            }} />
            {roleModels.length === 0 && <p className="text-secondary-text">No models for this role.</p>}
            <RadioGroup aria-label="Model" value={selection.modelId} disabled={busyConfig} hidden={roleModels.length === 0}
              onKeyDownCapture={keepModelArrowsOnRadios} onKeyDown={keepModelArrowsOnRadios}
              className="block" onValueChange={(modelId: string) => change(launchContextPatch(discovery, models, selection, { modelId }))}>
              <ul className="grid max-h-[28.875rem] gap-1.5 overflow-y-auto">
                {orderLaunchModels(models, recommendedModels).map((item) => {
                  const name = item.filename || item.id;
                  const visible = item.role === selection.role;
                  const warning = modelVerificationWarning(item);
                  const stateLabel = item.state === 'present' && item.managed === false
                    ? 'On disk' : modelStates[item.state as keyof typeof modelStates]?.label ?? item.state;
                  return (
                    <li key={item.id} hidden={!visible} data-selected={selection.modelId === item.id || undefined}
                      className="group/model grid min-h-[4.5rem] min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-2 rounded-surface border border-border px-2.5 py-2 data-selected:border-(--border-strong) [&>[data-task-active]]:col-span-full [&>[data-task-error]]:col-span-full">
                      {visible && <label className="flex min-w-0 items-center gap-2">
                        <RadioGroupItem value={item.id} aria-label={name} className="size-[13px]" />
                        <span className="grid min-w-0 gap-1">
                          <span className="line-clamp-2 wrap-anywhere leading-tight" title={name}>{name}</span>
                          <span className="flex flex-wrap items-center gap-x-1 text-xs text-secondary-text">
                            <span>{discovery.runtimes.find((candidate) => candidate.id === item.runtime)?.label ?? item.runtime}</span>
                            <span aria-hidden="true">·</span>
                            <span className="group-has-[[data-task-active]]/model:hidden">
                              {stateLabel}
                            </span>
                            <span className="hidden group-has-[[data-task-active]]/model:inline">Downloading</span>
                            {recommendedModels.includes(item.id) && <span>· Recommended</span>}
                            {warning && <Badge className="text-warning" variant="outline">Unverified</Badge>}
                          </span>
                        </span>
                      </label>}
                      <TaskButton api={api} object={name} start={() => downloadModel(api, item.id)}
                        taskIdentity={{ statePath: modelTaskPath(item.id), kind: 'modelDownload' }}
                        alreadyAvailable={item.state === 'present'} variant="outline" size="sm" disabled={busyConfig}
                        hideActionWhileActive failureMessage="The model download failed.">
                        Download
                      </TaskButton>
                      {visible && warning && <p className="col-span-full text-xs text-warning">{warning}</p>}
                    </li>
                  );
                })}
              </ul>
            </RadioGroup>
          </FieldSet>
          <div className="grid min-w-0 gap-4">
            <section aria-labelledby="new-runner-runtime" className="glass-card grid min-w-0 gap-3 rounded-lg p-4">
              <h2 id="new-runner-runtime" className="font-display text-lg font-medium">Runtime and backend</h2>
              <FieldGroup className="grid grid-cols-2 gap-3">
                <SelectField label="Runtime" value={selection.runtime} disabled={busyConfig} onChange={(value) => change(
                  launchContextPatch(discovery, models, selection, { runtime: value }),
                )} options={discovery.runtimes.filter((item) => item.id === selection.runtime ||
                  launchRuntimeOffersRole(discovery, models, item.id, selection.role)).map((item) => ({ value: item.id, label: item.label }))} />
                <SelectField label="Backend" value={selection.backend} disabled={busyConfig}
                  onChange={(backend) => change({ ...contextDefaults, backend })} options={[
                    { value: '', label: 'Select a backend' },
                    ...(selection.backend && !backends.some((item) => item.backend === selection.backend)
                      ? [{ value: selection.backend, label: `${selection.backend} · unavailable`, disabled: true }] : []),
                    ...backends.map(({ backend, state }) => ({ value: backend,
                      label: `${backend} · ${state === 'unknown' ? 'Not checked' : state}${recommendedCandidate?.backend === backend ? ' · recommended' : ''}` })),
                  ]} />
                {selection.runtime === 'llamacpp' && (
                  <SelectField label="Installed variant" value={selection.variant} disabled={busyConfig} onChange={(value) => change({
                    ...contextDefaults, variant: value,
                  })} options={[
                    { value: '', label: 'Select a variant' },
                    ...(selection.variant && !variants.some((item) => item.name === selection.variant)
                      ? [{ value: selection.variant, label: `${selection.variant} · unavailable`, disabled: true }] : []),
                    ...variants.map((item) => ({
                      value: item.name,
                      disabled: !launchVariantReady(item),
                      label: `${item.name} · ${launchVariantReady(item) ? 'ready' : item.error || 'unavailable'}`,
                    })),
                  ]} />
                )}
                {!!variant?.devices.length && (
                  <SelectField label="Device" value={selection.device} title={activeDevice?.description} disabled={busyConfig} onChange={(device) => change({
                    offloadMode: undefined, optionOverrides: undefined, removedDefaults: undefined, device,
                  })} options={[
                    ...(selection.device && !variant.devices.some((item) => (item.target || item.id) === selection.device)
                      ? [{ value: selection.device, label: `${selection.device} · unavailable`, disabled: true }] : []),
                    ...variant.devices.map((device) => ({ value: device.target || device.id, disabled: !device.verified, title: device.description,
                      label: `${device.description?.replace(/\s*\([^)]* MiB[^)]*\)$/, '') || device.id} · ${device.verified ? 'verified' : 'unverified'}` })),
                  ]} />
                )}
                <SelectField label="Offload" value={selection.offloadMode} disabled={busyConfig}
                  onChange={(offloadMode) => change({ offloadMode })}
                  options={[{ value: 'fit-to-memory', label: 'Fit to memory' }, { value: 'offload-all', label: 'Offload all' }]} />
                <Field>
                  <FieldLabel htmlFor="new-runner-port">Port</FieldLabel>
                  <Input id="new-runner-port" type={selection.portAuto ? 'text' : 'number'} min="1" max="65535"
                    value={selection.portAuto ? 'Automatic' : selection.port || ''} disabled={busyConfig || selection.portAuto}
                    onChange={(event) => change({ port: event.currentTarget.valueAsNumber || 0 }, 300)} />
                  <label className="flex items-center gap-2">
                    <Checkbox className="size-[13px]" disabled={busyConfig} checked={selection.portAuto}
                      onCheckedChange={(portAuto) => change({ portAuto })} />
                    Choose an available port automatically
                  </label>
                </Field>
              </FieldGroup>
              <div className="grid gap-2">
                <span className="text-secondary-text">{runtime?.installed ? 'Runtime installed.' : 'Runtime is not installed.'}</span>
                {selectedPackage && <SelectField label="Runtime package" value={selectedPackage.key} disabled={busyConfig}
                  options={runtimeCandidates.map((item) => ({
                    value: item.key,
                    label: `${item.label || item.backend || item.key}${item.installed ? ' · installed' : ''}${item.recommended ? ' · recommended' : ''}`,
                  }))}
                  onChange={setPackageKey} />}
                {candidates.map((item) => (
                  <div key={item.key} hidden={item.key !== selectedPackage?.key}>
                    <TaskButton api={api} object={item.label || discovery.runtimes.find(({ id }) => id === item.kind)?.label || item.kind}
                      taskIdentity={{ statePath: runtimeTaskPath(item.key), kind: 'runtimeInstall' }}
                      alreadyAvailable={item.installed}
                      start={() => installRuntime(api, item.key)} variant="outline" size="sm"
                      failureMessage="The runtime could not be installed." outputSource={operationLogSource('runtime', item.key)}
                      disabled={busyConfig || !!item.unavailableReason || !!item.missingPrerequisites?.length}>
                      Install
                    </TaskButton>
                  </div>
                ))}
                {selectedPackage && (!runtimeCheckError || runtimeCheckError !== selectedPackage.unavailableReason) &&
                  (selectedPackage.unavailableReason || !!selectedPackage.missingPrerequisites?.length) &&
                  <span className="text-secondary-text">
                    {selectedPackage.unavailableReason || selectedPackage.missingPrerequisites?.join(', ')}
                  </span>}
                {!runtime?.installed && runtimeQuery.isSuccess && !selectedPackage &&
                  <span className="text-secondary-text">No package is available for this runtime.</span>}
              </div>
              {selectedPackage && runtimeCheckError && <InlineError message={`${selectedPackage.kind === 'litert' ? 'LiteRT-LM' : selectedPackage.label} did not pass its check.`}
                detail={runtimeCheckError} outputSource={operationLogSource('runtime', selectedPackage.key)} />}
              {variant?.error && <InlineError message="The selected variant did not pass its check." detail={variant.error} />}
              <AdvancedOptions options={options} selection={selection} filter={filter} onFilter={setFilter}
                onChange={change} disabled={busyConfig} open={advancedOpen} onOpenChange={setAdvancedOpen} />
            </section>
            <section aria-labelledby="new-runner-review" className="glass-card grid min-w-0 gap-3 rounded-lg p-4">
              <h2 id="new-runner-review" className="font-display text-lg font-medium">Review</h2>
              {!busy && planning.pending && <p role="status" className="text-secondary-text">Preparing launch plan…</p>}
              {!busy && !plannedSelection && <p className="text-secondary-text">
                {!model ? 'Choose a model.' : model.state !== 'present' ? 'Download the selected model.' :
                  !runtime?.installed ? 'Install the selected runtime.' :
                  !backends.some(({ backend }) => backend === selection.backend) ? 'Choose a backend.' :
                  selection.runtime === 'llamacpp' && (!variant || !launchVariantReady(variant)) ? 'Choose a ready runtime variant.' :
                  variant && !launchVariantReady(variant, selection.device) ? 'Choose a verified device.' :
                  !selection.portAuto && (selection.port < 1 || selection.port > 65535 || !Number.isInteger(selection.port))
                    ? 'Enter a whole port number from 1 to 65535.' : 'Waiting for launch discovery.'}
              </p>}
              {plan?.displayCommand && <div className="grid gap-2 rounded-md border bg-muted p-3">
                <div className="flex items-center justify-between gap-2">
                  <h3 className="font-medium">Exact command</h3>
                  <Button variant="outline" size="sm" onClick={() => void copyCommand()}>Copy</Button>
                </div>
                <code className="break-all text-xs">{plan.displayCommand}</code>
              </div>}
              {(verificationWarning || !!plan?.warnings.length) && <ul aria-label="Plan warnings" className="list-disc space-y-1 pl-4 text-warning">
                {verificationWarning && <li><strong>Unverified.</strong> {verificationWarning}</li>}
                {plan?.warnings.map((warning) => <li key={warning}>{warning}</li>)}
              </ul>}
              {!!plan?.blockers.length && <ul aria-label="Plan blockers" className="list-disc space-y-1 pl-4 text-destructive">
                {plan.blockers.map((blocker) => <li key={blocker}>{blocker}</li>)}
              </ul>}
              {showRecovery && <div className="grid gap-2 rounded-md border p-3" aria-label="Busy port">
                <p>Port {blockedPort} is occupied.</p>
                {recovery?.reason && <p className="text-secondary-text">{recovery.reason}</p>}
                <div className="flex flex-wrap gap-2">
                  <Button variant="outline" size="sm"
                    disabled={busyConfig || !recovery?.killable || !recovery.confirmationId || recovery.confirmationId === staleRecoveryId}
                    onClick={() => {
                      if (recovery?.confirmationId) freePort(recovery.confirmationId);
                    }}>Free the port</Button>
                  <Button variant="outline" size="sm" disabled={busyConfig} onClick={chooseAnotherPort}>Use another port</Button>
                </div>
              </div>}
              <InlineError message={recoverError} onDismiss={recoveryMutation.reset} />
              {planning.error && <div className="flex flex-wrap items-center gap-2">
                <InlineError message={dismissedPlanError === planning.error ? undefined : planning.error}
                  onDismiss={() => setDismissedPlanError(planning.error)} />
                <Button variant="outline" size="sm" onClick={() => {
                  setDismissedPlanError(undefined);
                  planning.refresh();
                }}>Retry plan</Button>
              </div>}
              {route?.automatic ? <p>This runner becomes the {runnerRoleLabel(selection.role)} route when it is ready.</p> : route && (
                <label className="flex items-center gap-2">
                  <Checkbox className="size-[13px]" checked={route.checked} disabled={busyConfig}
                    onCheckedChange={(checked) => useNewRunnerDraft.setState({ route: checked })} />
                  Route {runnerRoleLabel(selection.role)} to this runner
                </label>
              )}
              {activeTask && <div aria-label="Launch task" className="flex flex-wrap items-center gap-2" aria-live="polite">
                <TaskProgress percent={task.percent} message={task.message || 'Starting…'} />
                {task.state !== 'completed' && <Button variant="outline" size="sm" onClick={task.cancel} disabled={task.cancelling}>
                  {task.cancelling ? 'Cancelling…' : 'Cancel'}
                </Button>}
              </div>}
              <InlineError message={inlineError} onDismiss={() => setInlineError(undefined)} />
              <InlineError message={task.error} onDismiss={task.dismissError} />
              <InlineError message={profileError} onDismiss={() => { saveProfile.reset(); resetProfile.reset(); }} />
              <div className="flex flex-wrap gap-2">
                <Button disabled={busyConfig || !readyPlan || !route} onClick={() => void submitLaunch()}>
                  {busy ? 'Launching…' : 'Launch'}
                </Button>
                <Button variant="outline" disabled={busyConfig || !plannedSelection}
                  onClick={() => { resetProfile.reset(); saveProfile.mutate(selection); }}>
                  {saveProfile.isPending ? 'Saving…' : 'Save as default'}
                </Button>
                <Button variant="outline" disabled={busyConfig || !selection.backend}
                  onClick={async () => {
                    saveProfile.reset();
                    try {
                      await resetProfile.mutateAsync(selection);
                      change({ offloadMode: undefined, optionOverrides: undefined, removedDefaults: undefined });
                    } catch { /* Inline feedback retains the server error. */ }
                  }}>{resetProfile.isPending ? 'Resetting…' : 'Reset default'}</Button>
                <Button variant="ghost" disabled={busy || profileBusy} onClick={() => {
                  resetDraftState();
                  returnFromNewRunner();
                }}>Discard</Button>
              </div>
            </section>
          </div>
        </div>
      )}
    </section>
  );
}

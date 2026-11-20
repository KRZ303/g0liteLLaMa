import { useEffect, useEffectEvent, useState } from 'react';
import {
  createLaunchAPI,
  recoveryFromError,
  type LaunchPlan,
  type LaunchSelection,
  type RecoveryCandidate,
} from '@shared/features/launch/launch';
import type { ApiClient } from '@shared/lib/api/client';
import { feedbackError } from './feedback';

interface PlanResult {
  plan?: LaunchPlan;
  recovery?: RecoveryCandidate;
  error?: string;
}

export function useLaunchPlan(api: ApiClient, selection: LaunchSelection | undefined, delay: number) {
  const key = selection === undefined ? undefined : JSON.stringify(selection);
  const [generation, setGeneration] = useState(0);
  const [result, setResult] = useState<{ key: string; generation: number; result: PlanResult }>();
  const current = result?.key === key && result?.generation === generation ? result?.result : undefined;

  const request = useEffectEvent(async (selectedKey: string, version: number, signal: AbortSignal) => {
    const next = await createLaunchAPI(api).plan(JSON.parse(selectedKey) as LaunchSelection, signal).then<PlanResult, PlanResult>(
      (plan) => plan.id && Date.parse(plan.expiresAt) <= Date.now()
        ? { error: 'The core returned an expired launch plan.' }
        : { plan, recovery: plan.recovery },
      (error) => {
        const recovery = recoveryFromError(error);
        return recovery === undefined ? { error: feedbackError(error, 'Launch planning failed.') } : { recovery };
      },
    );
    if (!signal.aborted) setResult({ key: selectedKey, generation: version, result: next });
  });

  useEffect(() => {
    if (key === undefined) return;
    const controller = new AbortController();
    const timer = window.setTimeout(() => void request(key, generation, controller.signal), delay);
    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [key, generation, delay]);

  const expires = Date.parse(current?.plan?.expiresAt ?? '');
  useEffect(() => {
    if (!Number.isFinite(expires)) return;
    const timer = window.setTimeout(() => setGeneration((value) => value + 1), Math.max(0, expires - Date.now()));
    return () => window.clearTimeout(timer);
  }, [expires]);

  return {
    ...current,
    pending: key !== undefined && current === undefined,
    refresh: () => setGeneration((value) => value + 1),
  };
}

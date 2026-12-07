import { useLocation, useNavigate } from 'react-router';
import type { LaunchPreset } from '@/features/launch/launch';
import { newRunnerPath } from './addresses';
import { prepareNewRunner } from './new-runner-draft';

export function useOpenNewRunner() {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  return (preset?: LaunchPreset) => {
    if (pathname === newRunnerPath || pathname === `${newRunnerPath}/`) return;
    prepareNewRunner(preset);
    void navigate(newRunnerPath, { state: { launchOrigin: pathname } });
  };
}

export function useReturnFromNewRunner() {
  const { state } = useLocation();
  const navigate = useNavigate();
  const origin = (state as { launchOrigin?: string } | null)?.launchOrigin;
  return (runnerHref?: string) => {
    if (!origin || (origin === '/' && runnerHref)) {
      void navigate(runnerHref ?? '/', { replace: true });
    } else {
      void navigate(-1);
    }
  };
}

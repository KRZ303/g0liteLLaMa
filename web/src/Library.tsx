import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { useNavigate } from 'react-router';
import { Badge } from '@/components/ui/badge';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { missingDefaultModels } from '@/features/resources/resources';
import type { ApiClient } from '@/lib/api/client';
import type { Runner, Task } from '@/lib/workspace';
import { LibraryModels } from './LibraryModels';
import { HuggingFaceDownload } from './LibraryHuggingFace';
import { LibraryRuntimes } from './LibraryRuntimes';
import { LibraryQueryError } from './LibraryFeedback';
import { createQueries } from './queries';

export function Library({ api, tasks, runners, section }: {
  api: ApiClient;
  tasks: readonly Task[];
  runners?: readonly Runner[];
  section: 'Models' | 'Suggestions' | 'Runtimes';
}) {
  const navigate = useNavigate();
  const queries = createQueries(api);
  const showingModels = section !== 'Runtimes';
  const models = useQuery({
    ...queries.models,
    enabled: showingModels,
    refetchOnMount: 'always',
    refetchInterval: 5_000,
  });
  const installs = useQuery(queries.runtimeInstalls);
  const runnerAssignments = useQuery({ ...queries.runners, enabled: showingModels });
  const discovery = useQuery({
    ...queries.discovery,
    enabled: showingModels && (models.data?.inventory.some(({ runtime, launchUnavailableReason }) =>
      runtime && !launchUnavailableReason) ?? false),
    staleTime: 0,
  });
  const [nextcloudURL, setNextcloudURL] = useState('');
  const missing = models.data && missingDefaultModels(models.data.suggestions, models.data.defaultSetupModelIDs);
  const installed = installs.data?.candidates.filter(({ installed }) => installed).length;
  const runtimeIssues = new Map(discovery.data?.runtimes.flatMap((runtime) => runtime.installed ? [] : [
    [runtime.id, runtime.error || `Install ${runtime.label} to launch this model.`] as const,
  ]));
  const inventory = models.data?.inventory.map((model) => {
    const reason = runtimeIssues.get(model.runtime);
    return reason && !model.launchUnavailableReason ? { ...model, launchUnavailableReason: reason } : model;
  });

  return (
    <Tabs value={section} onValueChange={(tab) => void navigate(`/library/${tab.toLowerCase()}`)} className="gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <TabsList variant="line" aria-label="Library">
          <TabsTrigger value="Models" className="px-2">Models</TabsTrigger>
          <TabsTrigger value="Suggestions" className="px-2">Suggestions</TabsTrigger>
          <TabsTrigger value="Runtimes" className="px-2">Runtimes
            {installed !== undefined && <Badge variant="secondary">{installed} installed</Badge>}
          </TabsTrigger>
        </TabsList>
        {showingModels && <HuggingFaceDownload api={api} />}
      </div>
      <TabsContent value={section === 'Suggestions' ? 'Suggestions' : 'Models'} className="grid grid-cols-1 gap-4">
        <LibraryQueryError error={models.error} message="The model inventory could not be loaded." retry={models.refetch} />
        {models.data?.inventory.some(({ managed }) => managed !== false) &&
          <LibraryQueryError error={runnerAssignments.error} message="Runner assignments could not be loaded." retry={runnerAssignments.refetch} />}
        {models.data && inventory && missing ? <LibraryModels api={api} showInventory={section === 'Models'} inventory={inventory} suggestions={models.data.suggestions}
          modelFolder={models.data.modelFolder} inventoryError={models.data.inventoryError}
          rescanning={models.isFetching} rescan={() => void models.refetch({ cancelRefetch: false })}
          missing={missing} tasks={tasks}
          runners={runnerAssignments.isError ? undefined : runners} nextcloudURL={nextcloudURL} setNextcloudURL={setNextcloudURL} /> :
          models.isPending && <p role="status">Loading models…</p>}
      </TabsContent>
      <TabsContent value="Runtimes" keepMounted className="grid grid-cols-1 gap-4">
        <LibraryQueryError error={installs.error} message="Runtime candidates could not be loaded." retry={installs.refetch} />
        {installs.data ? <LibraryRuntimes api={api} tasks={tasks} candidates={installs.data.candidates} uvState={installs.data.uvState} /> :
          installs.isPending && <p role="status">Loading runtimes…</p>}
      </TabsContent>
    </Tabs>
  );
}

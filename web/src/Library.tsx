import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { useNavigate } from 'react-router';
import { Badge } from '@/components/ui/badge';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { missingDefaultModels } from '@/features/resources/resources';
import type { ApiClient } from '@/lib/api/client';
import type { Runner, Task } from '@/lib/workspace';
import { LibraryModels } from './LibraryModels';
import { LibraryRuntimes } from './LibraryRuntimes';
import { LibraryQueryError } from './LibraryFeedback';
import { createQueries } from './queries';

export function Library({ api, tasks, runners, section }: {
  api: ApiClient;
  tasks: readonly Task[];
  runners?: readonly Runner[];
  section: 'Models' | 'Runtimes';
}) {
  const navigate = useNavigate();
  const queries = createQueries(api);
  const models = useQuery(queries.models);
  const installs = useQuery(queries.runtimeInstalls);
  const runnerAssignments = useQuery({ ...queries.runners, enabled: section === 'Models' });
  const [nextcloudURL, setNextcloudURL] = useState('');
  const missing = models.data && missingDefaultModels(models.data.models, models.data.defaultSetupModelIDs);
  const installed = installs.data?.candidates.filter(({ installed }) => installed).length;

  return (
    <Tabs value={section} onValueChange={(tab) => void navigate(tab === 'Runtimes' ? '/library/runtimes' : '/library/models')}>
      <TabsList variant="line" aria-label="Library">
        <TabsTrigger value="Models" className="px-2">Models
          {missing && <Badge variant="secondary">{missing.length} missing</Badge>}
        </TabsTrigger>
        <TabsTrigger value="Runtimes" className="px-2">Runtimes
          {installed !== undefined && <Badge variant="secondary">{installed} installed</Badge>}
        </TabsTrigger>
      </TabsList>
      <TabsContent value="Models" className="grid gap-3">
        <LibraryQueryError error={models.error} message="The model catalog could not be loaded." retry={models.refetch} />
        {models.data?.models.some(({ state }) => state === 'present') &&
          <LibraryQueryError error={runnerAssignments.error} message="Runner assignments could not be loaded." retry={runnerAssignments.refetch} />}
        {models.data && missing ? <LibraryModels api={api} models={models.data.models} missing={missing} tasks={tasks}
          runners={runnerAssignments.isError ? undefined : runners} nextcloudURL={nextcloudURL} setNextcloudURL={setNextcloudURL} /> :
          models.isPending && <p role="status">Loading models…</p>}
      </TabsContent>
      <TabsContent value="Runtimes" keepMounted className="grid gap-3">
        <LibraryQueryError error={installs.error} message="Runtime candidates could not be loaded." retry={installs.refetch} />
        {installs.data ? <LibraryRuntimes api={api} tasks={tasks} candidates={installs.data.candidates} uvState={installs.data.uvState} /> :
          installs.isPending && <p role="status">Loading runtimes…</p>}
      </TabsContent>
    </Tabs>
  );
}

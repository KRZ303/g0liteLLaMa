import { useQuery } from '@tanstack/react-query';
import { useNavigate } from 'react-router';
import { Button } from '@/components/ui/button';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import type { ApiClient } from '@/lib/api/client';
import { BenchmarkTool } from './BenchmarkTool';
import { DecisionsTool } from './DecisionsTool';
import { EmbeddingsTool } from './EmbeddingsTool';
import { RerankTool } from './RerankTool';
import { createQueries } from './queries';
import { toolTabs, type ToolTab } from './tool-decisions';

export function Tools({ api, section, ready }: { api: ApiClient; section: ToolTab; ready: boolean }) {
  const navigate = useNavigate();
  const runners = useQuery({ ...createQueries(api).runners, enabled: ready });
  const items = runners.data?.runners;
  return (
    <Tabs value={section} onValueChange={(tab) => void navigate(`/tools/${tab.toLowerCase()}`)}>
      <TabsList variant="line" aria-label="Tools">
        {toolTabs.map((tab) => <TabsTrigger key={tab} value={tab} className="px-2">{tab}</TabsTrigger>)}
      </TabsList>
      {!items && (runners.error
        ? <div className="flex items-center gap-3"><p role="alert" className="text-destructive">Runners could not be loaded.</p>
          <Button variant="outline" onClick={() => void runners.refetch()}>Retry</Button></div>
        : <p role="status">Loading runners…</p>)}
      <TabsContent value="Embeddings">{items && <EmbeddingsTool api={api} runners={items} />}</TabsContent>
      <TabsContent value="Rerank">{items && <RerankTool api={api} runners={items} />}</TabsContent>
      <TabsContent value="Decisions">{items && <DecisionsTool api={api} runners={items} />}</TabsContent>
      <TabsContent value="Benchmark">{items && <BenchmarkTool api={api} runners={items} />}</TabsContent>
    </Tabs>
  );
}

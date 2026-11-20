import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Textarea } from '@/components/ui/textarea';
import type { ApiClient } from '@/lib/api/client';
import type { Runner } from '@/lib/workspace';
import { SectionHeading } from './SectionHeading';
import { ToolRunnerPicker } from './ToolRunnerPicker';
import { feedbackError, InlineError, toastResult } from './feedback';
import { requestRerank, rerankSubmission, toolRunnerRoles, toolRunnerSelection } from './tool-decisions';
import { setRerank, useTools } from './tool-store';

const { roles, launchRole } = toolRunnerRoles('Rerank');

export function RerankTool({ api, runners }: { api: ApiClient; runners: readonly Runner[] }) {
  const state = useTools(({ rerank }) => rerank);
  const selection = toolRunnerSelection(runners, roles, state.runnerId);
  const { selected } = selection;
  const busy = state.controller !== undefined;
  const input = { query: state.query, documents: state.documents.map(({ text }) => text), topN: state.topN };
  const submission = rerankSubmission(input);

  async function run() {
    if (useTools.getState().rerank.controller || !selected || !submission.ready) return;
    const controller = new AbortController();
    setRerank({ controller, runnerId: selected.id, error: undefined });
    await requestRerank(api, selected, input, controller.signal).then((documents) => {
      if (useTools.getState().rerank.controller !== controller) return;
      controller.signal.throwIfAborted();
      setRerank({ result: { runnerId: selected.id, documents } });
      toastResult('Rerank', 'completed.');
    }).catch((error: unknown) => {
      if (useTools.getState().rerank.controller !== controller) return;
      if (controller.signal.aborted) toastResult('Rerank', 'cancelled.');
      else {
        setRerank({ error: feedbackError(error, 'The documents could not be ranked.') });
        toastResult('Rerank', 'failed.', { error: true, detail: feedbackError(error, '') || undefined });
      }
    }).finally(() => {
      if (useTools.getState().rerank.controller === controller) setRerank({ controller: undefined });
    });
  }

  return <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,0.85fr)] items-start gap-3">
    <form className="glass-card grid gap-3 p-[var(--card-pad)]" onSubmit={(event) => { event.preventDefault(); void run(); }}>
      <SectionHeading>Rank documents</SectionHeading>
      <ToolRunnerPicker {...selection} remember={!state.runnerId} launchRole={launchRole} disabled={busy}
        onChange={(runnerId) => setRerank({ runnerId, error: undefined })} />
      <div className="grid gap-1.5">
        <Label htmlFor="rerank-query">Query</Label>
        <Input id="rerank-query" value={state.query} disabled={busy}
          onChange={(event) => setRerank({ query: event.target.value, error: undefined })} />
      </div>
      <fieldset className="grid min-w-0 gap-2" disabled={busy}>
        <legend className="mb-2 font-medium">Documents</legend>
        {state.documents.map(({ id, text }, index) => <div className="grid gap-1.5" key={id}>
          <Label htmlFor={`rerank-document-${id}`}>Document {index + 1}</Label>
          <div className="flex items-start gap-2">
            <Textarea id={`rerank-document-${id}`} className="min-h-12 max-h-40" value={text}
              onChange={(event) => setRerank({ documents: state.documents.map((item) => item.id === id ? { id, text: event.target.value } : item), error: undefined })} />
            <Button variant="ghost" size="sm" aria-label={`Remove document ${index + 1}`}
              onClick={() => setRerank({ documents: state.documents.filter((item) => item.id !== id), error: undefined })}>Remove</Button>
          </div>
        </div>)}
        <Button variant="outline" className="justify-self-start" onClick={() => setRerank({
          documents: [...state.documents, { id: (state.documents.at(-1)?.id ?? 0) + 1, text: '' }], error: undefined,
        })}>Add document</Button>
      </fieldset>
      <div className="grid max-w-36 gap-1.5">
        <Label htmlFor="rerank-limit">Top N <span className="font-normal text-muted-foreground">(optional)</span></Label>
        <Input id="rerank-limit" type="number" min={1} disabled={busy} value={state.topN}
          aria-invalid={Boolean(submission.error)} aria-describedby={submission.error ? 'rerank-limit-error' : undefined}
          onChange={(event) => setRerank({ topN: event.target.value, error: undefined })} />
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Button type="submit" disabled={!selected || !submission.ready || busy}>{busy ? 'Ranking…' : 'Rerank'}</Button>
        {busy && <Button variant="outline" onClick={() => state.controller?.abort()}>Cancel</Button>}
      </div>
      {submission.error && <p id="rerank-limit-error" className="text-destructive" role="alert">{submission.error}</p>}
      <InlineError message={state.error} onDismiss={() => setRerank({ error: undefined })} />
    </form>
    <section className="glass-card grid min-w-0 gap-3 p-[var(--card-pad)]" aria-labelledby="rerank-result">
      <SectionHeading id="rerank-result">Ranking result</SectionHeading>
      {state.result ? <>
        <p className="wrap-anywhere text-muted-foreground">Runner: {state.result.runnerId}</p>
        <Table aria-labelledby="rerank-result" className="table-fixed">
        <TableHeader><TableRow>
          <TableHead className="w-12">Rank</TableHead><TableHead>Document</TableHead>
          <TableHead className="w-17 text-right">Original</TableHead><TableHead className="w-22 text-right">Score</TableHead>
        </TableRow></TableHeader>
        <TableBody>{state.result.documents.map(({ document, position, score }, index) => <TableRow key={position}>
          <TableCell>{index + 1}</TableCell><TableCell className="wrap-anywhere whitespace-pre-wrap">{document}</TableCell>
          <TableCell className="text-right">{position}</TableCell><TableCell className="text-right font-mono wrap-anywhere whitespace-normal">{score.toFixed(3)}</TableCell>
        </TableRow>)}</TableBody>
        </Table>
      </> : <p className="text-muted-foreground">The ranked documents and scores will appear here.</p>}
    </section>
  </div>;
}

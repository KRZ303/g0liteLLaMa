import { useEffect, useLayoutEffect, useRef, useState, type PointerEvent, type RefObject } from 'react';
import { ChevronDown, ChevronUp, CircleAlert, FileX2, Pause, Play } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import type { ApiClient } from '@/lib/api/client';
import type { CommittedEvent } from '@/lib/api/sse';
import { LOG_SEVERITIES, matchesLog, sanitizeStructuredEvidence, type Task } from '@/lib/workspace';
import { activityBarHeight, activityBarText, maxActivityHeight, minActivityHeight, useActivityPanel } from './activity-store';
import { InlineError, isActiveTask, TaskProgress, toastResult, useTaskCancellation } from './feedback';
import { LogList } from './LogList';

export { useActivityPanel } from './activity-store';

function useActivityDrag() {
  const drag = useRef<{ height: number; y: number; moved: boolean } | undefined>(undefined);

  function start(event: PointerEvent<HTMLElement>, height: number) {
    if (!event.isPrimary || event.button !== 0) return;
    event.preventDefault();
    event.currentTarget.focus({ preventScroll: true });
    drag.current = { height, y: event.clientY, moved: false };
    event.currentTarget.setPointerCapture(event.pointerId);
  }

  function move(event: PointerEvent<HTMLElement>) {
    const position = drag.current;
    if (!position || !event.currentTarget.hasPointerCapture(event.pointerId)) return;
    const distance = position.y - event.clientY;
    if (!position.moved && Math.abs(distance) < 4) return;
    position.moved = true;
    const { open, setHeight, setOpen } = useActivityPanel.getState();
    if (!open && distance <= 0) return;
    setHeight(position.height, distance);
    if (!open) setOpen(true);
  }

  function cancel() { drag.current = undefined; }

  return { start, move, cancel, moved: () => drag.current?.moved === true };
}

function latestLog({ logs, pending }: ReturnType<typeof useActivityPanel.getState>) {
  return pending.at(-1) ?? logs.at(-1);
}

function ActivityBar({ tasks, snapshotReady }: { tasks: readonly Task[]; snapshotReady: boolean }) {
  const open = useActivityPanel((state) => state.open);
  const [latest, setLatest] = useState(() => latestLog(useActivityPanel.getState()));
  const [acknowledged, setAcknowledged] = useState<Set<string>>();
  const { running, runningText, failures, output } = activityBarText(tasks, acknowledged, latest);
  const drag = useActivityDrag();
  const Chevron = open ? ChevronDown : ChevronUp;

  if (snapshotReady && (!acknowledged || open && failures.length > 0)) {
    setAcknowledged(new Set([...(acknowledged ?? []), ...failures]));
  }

  useEffect(() => {
    let timer: number | undefined;
    function schedulePreview() {
      if (timer !== undefined) return;
      timer = window.setTimeout(() => {
        timer = undefined;
        setLatest(latestLog(useActivityPanel.getState()));
      }, 250);
    }
    const unsubscribe = useActivityPanel.subscribe((state, previous) => {
      if (latestLog(state) !== latestLog(previous)) schedulePreview();
    });
    schedulePreview();
    return () => {
      window.clearTimeout(timer);
      unsubscribe();
    };
  }, []);

  return (
    <Button variant="ghost" aria-expanded={open} aria-controls="activity-panel" aria-describedby="activity-preview"
      className="flex w-full min-w-0 cursor-ns-resize touch-none justify-start gap-3 rounded-none px-[var(--card-pad)] text-[calc(var(--ui-font)_-_2px)] transition-none focus-visible:outline-offset-[-3px] active:translate-y-0"
      style={{ height: activityBarHeight }}
      onClick={(event) => {
        if (event.detail === 0 || !drag.moved()) useActivityPanel.getState().setOpen(!open);
        drag.cancel();
      }}
      onPointerDown={(event) => {
        const { height } = useActivityPanel.getState();
        drag.start(event, open ? Math.min(height, maxActivityHeight(window.innerHeight)) : 0);
      }}
      onPointerMove={drag.move} onPointerCancel={drag.cancel}>
      <span className="font-semibold">Activity</span>
      {running > 0 && <>
        <span className="rounded-sm bg-[var(--hover)] px-[5px] font-mono" aria-hidden="true">{running}</span>
        <span className="sr-only">{runningText}</span>
      </>}
      {acknowledged && !open && failures.length > 0 && <CircleAlert className="text-danger" role="img" aria-label="New task failure" />}
      <span id="activity-preview" className="min-w-0 flex-1 truncate text-left font-mono font-normal text-secondary-text" aria-hidden="true" title={output}>{output}</span>
      <Chevron className="text-secondary-text" aria-hidden="true" />
    </Button>
  );
}

function ActivityResize({ height, maximum }: { height: number; maximum: number }) {
  const setHeight = useActivityPanel((state) => state.setHeight);
  const drag = useActivityDrag();

  return (
    <div
      className="relative flex-[0_0_12px] cursor-ns-resize touch-none after:absolute after:inset-[4px_0_auto] after:mx-auto after:h-1 after:w-[68px] after:rounded-sm after:bg-[color:var(--glass-border-strong)] after:content-[''] hover:after:bg-primary focus-visible:after:bg-primary"
      role="separator"
      tabIndex={0}
      aria-label="Resize Activity panel"
      aria-controls="activity-tabs"
      aria-orientation="horizontal"
      aria-valuemin={minActivityHeight}
      aria-valuemax={maximum}
      aria-valuenow={height}
      aria-valuetext={`${height} pixels`}
      onPointerDown={(event) => drag.start(event, height)}
      onPointerMove={drag.move}
      onPointerCancel={drag.cancel}
      onKeyDown={(event) => {
        if (event.key !== 'ArrowUp' && event.key !== 'ArrowDown') return;
        event.preventDefault();
        setHeight(height, event.key === 'ArrowUp' ? 16 : -16);
      }}
    />
  );
}

function TaskRow({ api, task, selected }: { api: ApiClient; task: Task; selected: boolean }) {
  const row = useRef<HTMLElement>(null);
  const kind = task.kind || 'Task';
  const object = task.statePath || task.id;
  const active = isActiveTask(task);
  const { cancel, cancelling, error, dismissError } = useTaskCancellation(active ? task.id : undefined, api, task);
  const detail = task.status === 'failed' && task.error ? task.error : task.progress?.message || task.summary || task.error;
  const message = detail === undefined ? undefined : String(sanitizeStructuredEvidence(detail));

  useLayoutEffect(() => {
    if (selected) row.current?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
  }, [selected]);

  return (
    <article ref={row} aria-label={`${kind}: ${object}`} data-selected={selected}
      className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 px-2 py-[5px] [border-block-start:1px_solid_var(--hairline)] data-[selected=true]:rounded-sm data-[selected=true]:bg-[color:var(--selected)]">
      <div className="flex items-baseline gap-3 wrap-anywhere">
        <strong>{kind}</strong>
        <span>{object}</span>
        <Badge variant="outline" data-status={task.status}
          className="ms-auto inline h-auto w-auto shrink overflow-visible rounded-none border-0 p-0 text-[1em] leading-[inherit] font-normal whitespace-normal text-secondary-text transition-none data-[status=failed]:text-danger">
          {task.status}
        </Badge>
      </div>
      {active && (
        <Button variant="outline" size="sm" onClick={cancel} disabled={cancelling}>
          {cancelling ? 'Cancelling…' : 'Cancel'}
        </Button>
      )}
      <div className="col-span-full">
        {active || task.progress?.percent !== undefined
          ? <TaskProgress percent={task.progress?.indeterminate ? undefined : task.progress?.percent} message={message} />
          : message && <p className="text-secondary-text">{message}</p>}
        <InlineError message={error} onDismiss={dismissError} />
      </div>
    </article>
  );
}

function EventList({ events }: { events: readonly CommittedEvent[] }) {
  const [revision, setRevision] = useState<number>();

  return (
    <section aria-label="Server events">
      <h2 className="mb-1 font-[650]">Server events</h2>
      {events.length === 0 ? <p className="text-secondary-text">No server events yet.</p> : (
        <ol className="[&_:is(time,code)]:font-mono [&_:is(time,code)]:text-[0.9em] [&_:is(time,code)]:text-secondary-text">
          {events.map(({ action, revision: eventRevision }) => (
            <li key={eventRevision}>
              <Button
                variant="ghost"
                size="sm"
                className="grid w-full grid-cols-[max-content_minmax(0,1fr)_max-content] justify-items-start border-b-[color:var(--hairline)] text-start aria-expanded:bg-[color:var(--selected)] dark:aria-expanded:hover:bg-[color:var(--selected)]"
                aria-expanded={revision === eventRevision}
                onClick={() => setRevision(revision === eventRevision ? undefined : eventRevision)}
              >
                <time dateTime={action.time}>{action.time ? new Date(action.time).toLocaleTimeString() : '–'}</time>
                <strong>{action.type}</strong>
                <code>r{eventRevision}</code>
              </Button>
              {revision === eventRevision && (
                <dl aria-label="Event details"
                  className="my-1.5 grid grid-cols-[max-content_minmax(0,1fr)] gap-x-3 gap-y-1 rounded-md border border-[color:var(--hairline)] bg-[color:var(--glass-inset-bg)] p-2 wrap-anywhere [&_code]:whitespace-pre-wrap [&_code]:select-text [&_dt]:text-secondary-text">
                  <dt>Action</dt><dd>{action.id}</dd>
                  <dt>Source</dt><dd>{action.source || 'Not reported'}</dd>
                  <dt>Revision</dt><dd>{eventRevision}</dd>
                  <dt>Payload</dt>
                  <dd><code>{JSON.stringify(sanitizeStructuredEvidence(action.payload), null, 2) ?? 'Not reported'}</code></dd>
                </dl>
              )}
            </li>
          ))}
        </ol>
      )}
    </section>
  );
}

function LogFilter({ label, value, options, onChange }: {
  label: string;
  value: string;
  options: readonly string[];
  onChange: (value: string) => void;
}) {
  return (
    <label className="flex min-w-0 items-center gap-1.5 whitespace-nowrap text-xs text-secondary-text">
      {label}
      <NativeSelect size="sm" className="w-full min-w-0 [&_select]:truncate" value={value} onChange={(event) => onChange(event.target.value)}>
        <NativeSelectOption value="all">All</NativeSelectOption>
        {options.map((option) => (
          <NativeSelectOption key={option} value={option}>
            {label === 'Level' && option === 'unlabeled' ? 'Unlabeled' : option}
          </NativeSelectOption>
        ))}
      </NativeSelect>
    </label>
  );
}

function LogControls({ pinOnUpdate }: { pinOnUpdate: () => void }) {
  const logs = useActivityPanel((state) => state.logs);
  const pending = useActivityPanel((state) => state.pending.length);
  const paused = useActivityPanel((state) => state.paused);
  const { source, stream, level, text } = useActivityPanel((state) => state.logFilters);
  const setFilter = useActivityPanel((state) => state.setLogFilter);
  const sources = Array.from(new Set(logs.map((entry) => entry.source))).sort();
  const streams = Array.from(new Set(logs.map((entry) => entry.stream))).sort();
  if (source !== 'all' && !sources.includes(source)) sources.push(source);
  if (stream !== 'all' && !streams.includes(stream)) streams.push(stream);
  function togglePause() {
    if (paused && pending > 0) pinOnUpdate();
    useActivityPanel.getState().togglePause();
    toastResult('Logs', paused ? 'resumed.' : 'paused.');
  }

  function clearLogs() {
    pinOnUpdate();
    useActivityPanel.getState().clearLogs();
    toastResult('Logs', 'cleared.');
  }

  return (
    <div role="group" aria-label="Log controls"
      className="grid min-w-0 flex-1 grid-cols-[minmax(0,1.4fr)_repeat(2,minmax(0,1fr))_minmax(0,1.4fr)_auto_auto] items-center gap-2">
      <LogFilter label="Source" value={source} options={sources} onChange={(value) => setFilter('source', value)} />
      <LogFilter label="Stream" value={stream} options={streams} onChange={(value) => setFilter('stream', value)} />
      <LogFilter label="Level" value={level} options={LOG_SEVERITIES} onChange={(value) => setFilter('level', value)} />
      <Input aria-label="Text" type="search" className="h-7 min-w-0" value={text} placeholder="Filter logs" onChange={(event) => setFilter('text', event.target.value)} />
      <Button variant="outline" size="sm" onClick={togglePause}>
        {paused ? <Play data-icon="inline-start" aria-hidden="true" /> : <Pause data-icon="inline-start" aria-hidden="true" />}
        {paused ? `Follow (${pending} pending)` : 'Pause'}
      </Button>
      <Button variant="outline" size="sm" onClick={clearLogs}>
        <FileX2 data-icon="inline-start" aria-hidden="true" />
        Clear
      </Button>
    </div>
  );
}

function LogLines({ active, pinnedRef }: { active: boolean; pinnedRef: RefObject<boolean> }) {
  const logs = useActivityPanel((state) => state.logs);
  const { source, stream, level, text } = useActivityPanel((state) => state.logFilters);
  const list = useRef<HTMLUListElement>(null);
  const visibleLogs = logs.filter((entry) => matchesLog(entry, source, stream, level, text));

  useLayoutEffect(() => {
    const element = list.current;
    if (active && pinnedRef.current && element) element.scrollTop = element.scrollHeight;
  }, [active, logs, level, pinnedRef, source, stream, text]);

  return (
    <LogList
      ref={list}
      aria-label="Log lines"
      className="h-full px-1"
      onScroll={({ currentTarget }) => {
        const { scrollTop, scrollHeight, clientHeight } = currentTarget;
        pinnedRef.current = scrollHeight - scrollTop - clientHeight <= 24;
      }}
    >
      {visibleLogs.length === 0 ? <li>No buffered log lines match these filters.</li> : visibleLogs.map((entry) => (
        <li key={entry.key}>
          <code>{entry.source} · {entry.stream} · {entry.severity}</code>
          <span>{entry.line}</span>
        </li>
      ))}
    </LogList>
  );
}

function taskPriority(task: Task): number {
  if (task.status === 'running') return 0;
  return task.status === 'pending' ? 1 : 2;
}

function ActivityPanel({ api, tasks, events }: { api: ApiClient; tasks: readonly Task[]; events: readonly CommittedEvent[] }) {
  const open = useActivityPanel((state) => state.open);
  const height = useActivityPanel((state) => state.height);
  const tab = useActivityPanel((state) => state.tab);
  const setTab = useActivityPanel((state) => state.setTab);
  const selectedTask = useActivityPanel((state) => state.selectedTask);
  const logsPinned = useRef(true);
  const [maximum, setMaximum] = useState(() => maxActivityHeight(window.innerHeight));
  const effectiveHeight = Math.min(height, maximum);
  const sortedTasks = [...tasks].sort((left, right) => taskPriority(left) - taskPriority(right));

  useEffect(() => {
    function updateMaximum() { setMaximum(maxActivityHeight(window.innerHeight)); }
    window.addEventListener('resize', updateMaximum);
    return () => window.removeEventListener('resize', updateMaximum);
  }, []);

  return (
    <section id="activity-panel" aria-label="Activity" inert={!open} aria-hidden={!open} data-open={open}
      className="grid grid-rows-[0fr] data-[open=true]:grid-rows-[1fr] motion-safe:transition-[grid-template-rows] motion-safe:duration-200">
      <div className="flex min-h-0 min-w-0 flex-col justify-end overflow-clip">
        <div className="flex min-w-0 shrink-0 flex-col border-b border-[color:var(--hairline)] px-[var(--card-pad)] pb-2" style={{ height: effectiveHeight }}>
          <ActivityResize height={effectiveHeight} maximum={maximum} />
          <Tabs className="min-h-0 flex-1 gap-1.5" id="activity-tabs" value={tab} onValueChange={setTab}>
            <div className="flex min-w-0 shrink-0 items-center gap-3">
              <TabsList className="shrink-0" aria-label="Activity views" variant="line" activateOnFocus>
                <TabsTrigger value="tasks">Tasks and events</TabsTrigger>
                <TabsTrigger value="logs">Logs</TabsTrigger>
              </TabsList>
              {tab === 'logs' && <LogControls pinOnUpdate={() => { logsPinned.current = true; }} />}
            </div>
            <TabsContent value="tasks" className="grid min-h-0 content-start gap-3 overflow-auto px-1 pt-1 pb-0.5" keepMounted>
              <section aria-label="Tasks">
                <h2 className="mb-1 font-[650]">Tasks</h2>
                {sortedTasks.length === 0 ? <p className="text-secondary-text">No tasks yet.</p> : sortedTasks.map((task) => (
                  <TaskRow key={task.id} api={api} task={task} selected={open && tab === 'tasks' && selectedTask === task.id} />
                ))}
              </section>
              <EventList events={events} />
            </TabsContent>
            <TabsContent value="logs" className="min-h-0" keepMounted>
              <LogLines active={open && tab === 'logs'} pinnedRef={logsPinned} />
            </TabsContent>
          </Tabs>
        </div>
      </div>
    </section>
  );
}

export function ActivityDock({ api, tasks, events, snapshotReady }: {
  api: ApiClient;
  tasks: readonly Task[];
  events: readonly CommittedEvent[];
  snapshotReady: boolean;
}) {
  return (
    <div className="glass-chrome col-start-2 min-w-0 overflow-clip rounded-surface">
      <ActivityPanel api={api} tasks={tasks} events={events} />
      <ActivityBar tasks={tasks} snapshotReady={snapshotReady} />
    </div>
  );
}

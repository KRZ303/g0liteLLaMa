import { Autocomplete } from '@base-ui/react/autocomplete';
import { ChevronRight, Search } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { Link } from 'react-router';
import type { Runner, Task } from '@/lib/workspace';
import { runnerRuntimeLabel } from '@/features/runners/runners';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogTitle, DialogTrigger } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { destinations, newRunnerPath } from './addresses';
import { useOpenNewRunner } from './new-runner-navigation';

interface CommandPaletteProps {
  tasks: readonly Task[];
  runners?: readonly Runner[];
  runnerCommands: readonly Command[];
  runnersAddress: string;
  activityOpen: boolean;
  onSelectTask: (id: string) => void;
  onToggleActivity: () => void;
  onCycleTheme: () => void;
  onCycleAccent: () => void;
  onSignOut?: () => void;
}

type Command = { id: string; label: string; detail?: string; keywords?: string } &
  ({ to: string } | { run: () => void });

const navigation: Command[] = Object.entries(destinations).filter(([path]) => path !== newRunnerPath).map(([path, destination]) => ({
  id: path,
  label: 'section' in destination ? `${destination.page}, ${destination.section}` : destination.page,
  detail: path,
  to: path,
}));

export function CommandPalette({
  tasks, runners, runnerCommands, runnersAddress, activityOpen, onSelectTask, onToggleActivity, onCycleTheme, onCycleAccent, onSignOut,
}: CommandPaletteProps) {
  const [open, setOpen] = useState(false);
  const openNewRunner = useOpenNewRunner();
  const input = useRef<HTMLInputElement>(null);
  const mac = /Mac/.test(navigator.platform);

  useEffect(() => {
    function onKeyDown(event: KeyboardEvent) {
      if (event.isComposing || !(event.metaKey || event.ctrlKey) || event.key.toLowerCase() !== 'k') return;
      event.preventDefault();
      setOpen(true);
    }

    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  const actions: Command[] = [
    { id: 'new-runner', label: 'New runner', keywords: 'launch', run: () => openNewRunner() },
    { id: 'activity', label: activityOpen ? 'Close Activity' : 'Open Activity', keywords: 'panel logs events tasks', run: onToggleActivity },
    { id: 'theme', label: 'Cycle theme', keywords: 'system dark light appearance', run: onCycleTheme },
    { id: 'accent', label: 'Cycle accent', keywords: 'bone iris peony colour color appearance', run: onCycleAccent },
    ...runnerCommands,
  ];
  if (onSignOut) actions.push({ id: 'sign-out', label: 'Sign out', keywords: 'account logout', run: onSignOut });

  const groups = [
    { label: 'Navigate', items: navigation.map((command) => command.id === '/' ? { ...command, to: runnersAddress } : command) },
    { label: 'Actions', items: actions },
    {
      label: 'Entities',
      items: [
        ...(runners ?? []).map((runner): Command => ({
          id: `runner-${runner.id}`,
          label: runner.id,
          detail: runner.state,
          keywords: ['runner', runner.role, runner.runtime, runnerRuntimeLabel(runner.runtime), runner.backend, runner.modelId].join(' '),
          to: `/?${new URLSearchParams({ runner: runner.id })}`,
        })),
        ...tasks.map((task): Command => ({
          id: `task-${task.id}`,
          label: task.id,
          detail: `${task.kind} · ${task.status}`,
          keywords: `task ${task.statePath ?? ''}`,
          run: () => onSelectTask(task.id),
        })),
      ],
    },
  ];

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger render={<Button variant="outline" aria-keyshortcuts={mac ? 'Meta+K' : 'Control+K'} />}>
        <Search data-icon="inline-start" aria-hidden="true" />
        Search and run
        <kbd className="text-xs text-muted-foreground" aria-hidden="true">{mac ? 'Cmd K' : 'Ctrl K'}</kbd>
      </DialogTrigger>
      <DialogContent initialFocus={input} className="sm:max-w-[39rem]">
        <DialogTitle>Command palette</DialogTitle>
        <Autocomplete.Root
          items={groups}
          filter={(item: Command, query) => {
            const keywords = `${item.label} ${item.detail ?? ''} ${item.keywords ?? ''}`.toLowerCase();
            return query.trim().toLowerCase().split(/\s+/).every((term) => keywords.includes(term));
          }}
          inline
          open
          autoHighlight="always"
          keepHighlight
        >
          <Autocomplete.Input
            ref={input}
            render={<Input className="h-[var(--control-height)]" />}
            aria-label="Search commands"
            placeholder="Search workspaces, actions, and loaded entities"
          />
          <Autocomplete.List className="max-h-[min(32.5rem,calc(100dvh-12.5rem))] overflow-y-auto" aria-label="Command results">
            {(group: (typeof groups)[number]) => (
              <Autocomplete.Group key={group.label} items={group.items}>
                <Autocomplete.GroupLabel className="px-3 py-2 text-xs font-medium uppercase text-muted-foreground">
                  {group.label}
                </Autocomplete.GroupLabel>
                <Autocomplete.Collection>
                  {(item: Command) => (
                    <Autocomplete.Item
                      className="group flex min-h-11 cursor-pointer items-center justify-between gap-3 rounded-lg px-3 py-1.5 data-highlighted:bg-[var(--selected)]"
                      key={item.id}
                      value={item}
                      render={'to' in item ? <Link to={item.to} tabIndex={-1} /> : undefined}
                      onClick={() => {
                        setOpen(false);
                        if ('run' in item) item.run();
                      }}
                    >
                      <span className="min-w-0">
                        <strong className="block truncate font-medium">{item.label}</strong>
                        {item.detail && <small className="block truncate text-muted-foreground">{item.detail}</small>}
                      </span>
                      <ChevronRight className="size-4 shrink-0 text-primary opacity-0 group-data-highlighted:opacity-100" aria-hidden="true" />
                    </Autocomplete.Item>
                  )}
                </Autocomplete.Collection>
              </Autocomplete.Group>
            )}
          </Autocomplete.List>
          <Autocomplete.Empty>
            <div className="flex min-h-24 flex-col items-center justify-center gap-2">
              <p className="text-muted-foreground">No matching commands.</p>
              <Autocomplete.Clear render={<Button variant="outline" size="sm" />}>Clear search</Autocomplete.Clear>
            </div>
          </Autocomplete.Empty>
        </Autocomplete.Root>
      </DialogContent>
    </Dialog>
  );
}

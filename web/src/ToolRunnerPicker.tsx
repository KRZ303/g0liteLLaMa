import { useEffect, useEffectEvent } from 'react';
import { Button } from '@/components/ui/button';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import type { LaunchRole } from '@/features/launch/launch';
import type { Runner } from '@/lib/workspace';
import { useOpenNewRunner } from './new-runner-navigation';
import { toolRunnerState, type toolRunnerSelection } from './tool-decisions';

export function ToolRunnerPicker({ candidates, selected, retained, unavailable, remember, launchRole, disabled, onChange }:
  ReturnType<typeof toolRunnerSelection> & {
  remember?: boolean;
  launchRole: LaunchRole;
  disabled: boolean;
  onChange: (id: string) => void;
}) {
  const openNewRunner = useOpenNewRunner();
  const selectedId = selected?.id ?? retained;
  const rememberChoice = useEffectEvent((id: string) => onChange(id));
  useEffect(() => {
    if (remember && selectedId) rememberChoice(selectedId);
  }, [remember, selectedId]);

  if (!selectedId) return <div className="flex flex-wrap items-center gap-3">
    <p className="text-muted-foreground" role="status">No usable runner for this tool.</p>
    <Button variant="outline" onClick={() => openNewRunner({ role: launchRole })}>Launch one</Button>
  </div>;

  const label = ({ id, modelId }: Pick<Runner, 'id' | 'modelId'>) => `${id} · ${modelId || 'model unset'}`;
  const items = candidates.map((runner) => ({ value: runner.id, label: label(runner), disabled: false }));
  if (retained) items.unshift({ value: retained, label: unavailable ? label(unavailable) : retained, disabled: true });
  return <div className="grid min-w-0 gap-1.5">
    <Label id="tool-runner-label">Runner</Label>
    <Select items={items} value={selectedId} onValueChange={(id) => { if (id !== null) onChange(id); }}
      disabled={disabled || candidates.length === 0}>
      <SelectTrigger aria-labelledby="tool-runner-label" className="w-full min-w-0"><SelectValue /></SelectTrigger>
      <SelectContent alignItemWithTrigger={false} align="start">
        {items.map(({ value, label, disabled }) => <SelectItem key={value} value={value} disabled={disabled}>{label}</SelectItem>)}
      </SelectContent>
    </Select>
    {retained && <p className="text-muted-foreground wrap-anywhere" role="status">{retained} is {toolRunnerState(unavailable)}.</p>}
    {candidates.length === 0 && <Button variant="outline" className="justify-self-start" disabled={disabled}
      onClick={() => openNewRunner({ role: launchRole })}>Launch one</Button>}
  </div>;
}

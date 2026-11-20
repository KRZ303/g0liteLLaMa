import { Button } from '@/components/ui/button';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import type { LaunchRole } from '@shared/features/launch/launch';
import type { Runner } from '@shared/lib/workspace';
import { openNewRunner } from './new-runner-draft';

export function ToolRunnerPicker({ candidates, selected, launchRole, disabled, onChange }: {
  candidates: Runner[];
  selected: Runner | undefined;
  launchRole: LaunchRole;
  disabled: boolean;
  onChange: (id: string) => void;
}) {
  if (!selected) return <div className="flex flex-wrap items-center gap-3">
    <p className="text-muted-foreground" role="status">No usable runner for this tool.</p>
    <Button variant="outline" onClick={() => openNewRunner({ role: launchRole })}>Launch one</Button>
  </div>;

  const items = candidates.map(({ id, modelId }) => ({ value: id, label: `${id} · ${modelId || 'model unset'}` }));
  return <div className="grid min-w-0 gap-1.5">
    <Label id="tool-runner-label">Runner</Label>
    <Select items={items} value={selected.id} onValueChange={(id) => { if (id !== null) onChange(id); }} disabled={disabled}>
      <SelectTrigger aria-labelledby="tool-runner-label" className="w-full min-w-0"><SelectValue /></SelectTrigger>
      <SelectContent alignItemWithTrigger={false} align="start">
        {items.map(({ value, label }) => <SelectItem key={value} value={value}>{label}</SelectItem>)}
      </SelectContent>
    </Select>
  </div>;
}

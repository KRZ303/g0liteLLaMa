import { cn } from '@/lib/utils';

export function BrandMark() {
  return (
    <span className={cn(
      'grid size-[calc(var(--nav-item-height)_-_10px)] flex-none place-items-center rounded-md border',
      'border-[color:color-mix(in_srgb,var(--identity-end)_34%,transparent)] text-white',
      'bg-[linear-gradient(140deg,var(--identity-start),var(--identity-end))]',
      '[box-shadow:var(--glass-highlight),0_8px_22px_-8px_color-mix(in_srgb,var(--identity-start)_65%,transparent)]',
      'text-[calc(var(--ui-font)_-_1px)] font-extrabold tracking-[-0.06em]',
    )} aria-hidden="true">G0</span>
  );
}

import type { ComponentProps } from 'react';
import { cn } from '@/lib/utils';

export function LogList({ className, ...props }: ComponentProps<'ul'>) {
  return (
    <ul
      className={cn(
        'min-h-0 overflow-auto text-secondary-text [&_code]:text-muted-text',
        '[&_li]:grid [&_li]:grid-cols-[max-content_minmax(0,1fr)] [&_li]:gap-2.5 [&_li]:py-[3px]',
        '[&_li]:[border-block-start:1px_solid_var(--hairline)] [&_li]:font-mono [&_li]:text-[0.85em] [&_li]:wrap-anywhere [&_li]:select-text',
        className,
      )}
      {...props}
    />
  );
}

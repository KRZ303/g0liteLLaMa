import { Copy, Minus, Square, X } from 'lucide-react';
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { BrandMark } from './BrandMark';
import './window-chrome.css';

type ResizeEdge = 'n' | 'ne' | 'e' | 'se' | 's' | 'sw' | 'w' | 'nw';
type WindowCommand = 'ready' | 'controls-rendered' | 'unready' | 'minimize' | 'toggle-maximize' | 'toggle-fullscreen' | 'close' |
  'drag' | 'double-click' | `resize:${ResizeEdge}-resize`;
type WindowMessagePort = { postMessage: (message: string) => void };
type WindowState = { maximized: boolean; fullscreen: boolean; platform: 'darwin' | 'windows' };
type WindowStateEvent = WindowState & { generation: number; requestControls?: boolean };
export type DesktopWindow = WindowState & { controlsRequest: number; send: (command: WindowCommand) => void };

function windowMessagePort() {
  const native = window as Window & {
    chrome?: { webview?: WindowMessagePort };
    webkit?: { messageHandlers?: { external?: WindowMessagePort } };
  };
  return native.chrome?.webview ?? native.webkit?.messageHandlers?.external;
}

export function useDesktopWindow() {
  const [desktopWindow, setDesktopWindow] = useState<DesktopWindow>();

  useEffect(() => {
    const port = windowMessagePort();
    if (typeof port?.postMessage !== 'function') return;
    let active = true;
    let generation = Math.round(performance.timeOrigin * 1000);
    let controlsRequest = 0;

    function senderFor(documentGeneration: number) {
      return (command: WindowCommand) => port?.postMessage(`g0litellama:window:${command}:${documentGeneration}`);
    }

    let send = senderFor(generation);

    function readState(event: Event) {
      if (!active || !(event instanceof CustomEvent)) return;
      const state = event.detail as Partial<WindowStateEvent> | null;
      if (state?.generation !== generation || typeof state.maximized !== 'boolean' || typeof state.fullscreen !== 'boolean' ||
          (state.platform !== 'darwin' && state.platform !== 'windows')) return;
      if (state.requestControls === true) controlsRequest += 1;
      setDesktopWindow({ maximized: state.maximized, fullscreen: state.fullscreen, platform: state.platform, controlsRequest, send });
    }

    function requestState() {
      if (active) send('ready');
    }

    function releaseControls() {
      active = false;
      send('unready');
    }

    function resumeControls(event: PageTransitionEvent) {
      if (!event.persisted) return;
      active = true;
      generation = Math.max(generation + 1, Math.round((performance.timeOrigin + performance.now()) * 1000));
      send = senderFor(generation);
      requestState();
    }

    window.addEventListener('g0lite-window-state', readState);
    window.addEventListener('focus', requestState);
    window.addEventListener('pagehide', releaseControls);
    window.addEventListener('pageshow', resumeControls);
    requestState();
    return () => {
      window.removeEventListener('g0lite-window-state', readState);
      window.removeEventListener('focus', requestState);
      window.removeEventListener('pagehide', releaseControls);
      window.removeEventListener('pageshow', resumeControls);
    };
  }, []);

  useEffect(() => {
    if (desktopWindow?.platform !== 'darwin') return;

    function toggleFullscreen(event: KeyboardEvent) {
      if (event.defaultPrevented || event.repeat || !event.ctrlKey || !event.metaKey ||
          event.altKey || event.shiftKey || event.code !== 'KeyF') return;
      event.preventDefault();
      desktopWindow?.send('toggle-fullscreen');
    }

    window.addEventListener('keydown', toggleFullscreen);
    return () => window.removeEventListener('keydown', toggleFullscreen);
  }, [desktopWindow]);

  return desktopWindow;
}

export function WindowDragArea({ desktopWindow, children, className }: {
  desktopWindow?: DesktopWindow;
  children: ReactNode;
  className?: string;
}) {
  const origin = useRef<{ x: number; y: number }>(undefined);

  useEffect(() => {
    const send = desktopWindow?.send;
    if (!send) return;

    function disarm() { origin.current = undefined; }
    function move(event: MouseEvent) {
      const start = origin.current;
      if (!start) return;
      if ((event.buttons & 1) === 0) {
        disarm();
        return;
      }
      if (Math.hypot(event.clientX - start.x, event.clientY - start.y) < 3) return;
      disarm();
      send?.('drag');
    }

    window.addEventListener('mousemove', move, true);
    window.addEventListener('mouseup', disarm, true);
    window.addEventListener('blur', disarm);
    return () => {
      window.removeEventListener('mousemove', move, true);
      window.removeEventListener('mouseup', disarm, true);
      window.removeEventListener('blur', disarm);
    };
  }, [desktopWindow?.send]);

  return (
    <div
      data-window-drag={desktopWindow ? '' : undefined}
      className={cn(className, desktopWindow && 'self-stretch select-none')}
      onMouseDown={desktopWindow ? (event) => {
        origin.current = event.button === 0 && event.detail === 1 ? { x: event.clientX, y: event.clientY } : undefined;
      } : undefined}
      onDoubleClick={desktopWindow ? (event) => {
        if (event.button !== 0) return;
        origin.current = undefined;
        desktopWindow.send('double-click');
      } : undefined}
    >
      {children}
    </div>
  );
}

export function WindowControls({ desktopWindow }: { desktopWindow: DesktopWindow }) {
  const { controlsRequest, send } = desktopWindow;
  const restore = desktopWindow.maximized || desktopWindow.fullscreen;
  const toggleLabel = restore ? 'Restore window' : 'Maximize window';

  useLayoutEffect(() => {
    send('controls-rendered');
  }, [controlsRequest, send]);

  return (
    <div role="group" aria-label="Window controls" className="flex items-center gap-1 border-s border-border ps-2">
      <Button type="button" size="icon-sm" variant="ghost" aria-label="Minimize window" title="Minimize window"
        onClick={() => desktopWindow.send('minimize')}>
        <Minus aria-hidden="true" />
      </Button>
      <Button type="button" size="icon-sm" variant="ghost" aria-label={toggleLabel} title={toggleLabel}
        onClick={() => desktopWindow.send('toggle-maximize')}>
        {restore ? <Copy aria-hidden="true" /> : <Square aria-hidden="true" />}
      </Button>
      <Button type="button" size="icon-sm" variant="ghost" aria-label="Close window" title="Close window"
        className="hover:bg-destructive/15 hover:text-destructive dark:hover:bg-destructive/20"
        onClick={() => desktopWindow.send('close')}>
        <X aria-hidden="true" />
      </Button>
    </div>
  );
}

export function WindowTitlebar({ desktopWindow, title, children }: {
  desktopWindow?: DesktopWindow;
  title?: ReactNode;
  children?: ReactNode;
}) {
  const hasToolbar = children !== undefined;
  return (
    <header className={cn(
      'z-1 grid min-w-0 items-center gap-2.5 pr-3.5 pl-5',
      desktopWindow ? 'desktop-window-titlebar' : 'glass-chrome rounded-xl',
      hasToolbar
        ? desktopWindow ? 'grid-cols-[minmax(max-content,1fr)_minmax(0,max-content)_repeat(4,max-content)]'
          : 'grid-cols-[minmax(max-content,1fr)_minmax(0,max-content)_repeat(3,max-content)]'
        : 'grid-cols-[minmax(0,1fr)_auto]',
    )}>
      <WindowDragArea desktopWindow={desktopWindow} className="flex items-center">
        {desktopWindow && <div className={cn('flex flex-none items-center gap-3 font-display tracking-[-0.03em]',
          hasToolbar && 'w-[calc(var(--rail-width)_+_var(--shell-gap))]')}>
          <BrandMark />
          <strong>g0liteLLaMa</strong>
        </div>}
        {title}
      </WindowDragArea>
      {children}
      {desktopWindow && <WindowControls desktopWindow={desktopWindow} />}
    </header>
  );
}

const resizeEdges = {
  n: 'inset-x-3 top-0 h-1.5 cursor-ns-resize',
  ne: 'top-0 right-0 size-3 cursor-nesw-resize',
  e: 'inset-y-3 right-0 w-1.5 cursor-ew-resize',
  se: 'right-0 bottom-0 size-3 cursor-nwse-resize',
  s: 'inset-x-3 bottom-0 h-1.5 cursor-ns-resize',
  sw: 'bottom-0 left-0 size-3 cursor-nesw-resize',
  w: 'inset-y-3 left-0 w-1.5 cursor-ew-resize',
  nw: 'top-0 left-0 size-3 cursor-nwse-resize',
} satisfies Record<ResizeEdge, string>;

export function WindowResizeEdges({ desktopWindow }: { desktopWindow?: DesktopWindow }) {
  const origin = useRef<{ id: number; x: number; y: number }>(undefined);
  if (desktopWindow?.platform !== 'windows' || desktopWindow.maximized || desktopWindow.fullscreen) return null;

  return Object.entries(resizeEdges).map(([edge, position]) => (
    <div key={edge} aria-hidden="true" data-window-resize={edge}
      className={cn('fixed z-40 select-none touch-none', position)}
      onPointerDown={(event) => {
        if (!event.isPrimary || event.button !== 0) return;
        origin.current = { id: event.pointerId, x: event.clientX, y: event.clientY };
        event.currentTarget.setPointerCapture(event.pointerId);
      }}
      onPointerMove={(event) => {
        const start = origin.current;
        if (start?.id !== event.pointerId || (event.buttons & 1) === 0 ||
            (event.clientX === start.x && event.clientY === start.y)) return;
        origin.current = undefined;
        event.currentTarget.releasePointerCapture(event.pointerId);
        desktopWindow.send(`resize:${edge as ResizeEdge}-resize`);
      }}
      onLostPointerCapture={() => { origin.current = undefined; }}
    />
  ));
}

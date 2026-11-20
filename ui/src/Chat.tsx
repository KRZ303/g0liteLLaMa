import { needsFirstChat } from './setup-decisions';
import { MessageSquarePlus, Pencil, Send, Square, Trash2 } from 'lucide-react';
import { Fragment, useEffect, useEffectEvent, useLayoutEffect, useRef, useState, type FormEvent, type ReactNode } from 'react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible';
import {
  Dialog, DialogClose, DialogContent, DialogFooter, DialogHeader, DialogTitle,
} from '@/components/ui/dialog';
import { Field, FieldLabel } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { cn } from '@/lib/utils';
import {
  chatMessageKey, chatRunnerEligible, chatRunnerPatch, isModelContextMessage, latestAssistantIndex, MAX_CHAT_MESSAGES,
  runnerAvailability, type ChatSession, type RunnerAvailability,
} from '@shared/features/chat/chat';
import { canRunnerAction, visibleRunners } from '@shared/features/runners/runners';
import type { ApiClient } from '@shared/lib/api/client';
import type { Runner, WorkspaceSnapshot } from '@shared/lib/workspace';
import { ChatGeneration, ChatTextarea } from './ChatGeneration';
import { defaultChatRunner, mainChatRunner } from './chat-decisions';
import { useChat } from './chat-store';
import { ConfirmDialog, feedbackError, InlineError } from './feedback';
import { openNewRunner } from './new-runner-draft';
import { RunnerBadge, RunnerProgress } from './RunnerDisplay';
import type { RunnerActions } from './runner-actions';

const emptyRunners: readonly Runner[] = [];
const transcriptPositions = new Map<string, number>();

function ChatTranscript({ id, messages, thinking, thinkingText }: Pick<ChatSession, 'id' | 'messages' | 'thinking' | 'thinkingText'>) {
  const scroll = useRef<HTMLDivElement>(null);
  const pinned = useRef(true);
  const visible = messages.slice(-MAX_CHAT_MESSAGES);
  const thinkingIndex = latestAssistantIndex(visible);

  useLayoutEffect(() => {
    const node = scroll.current;
    if (!node) return;
    const position = transcriptPositions.get(id);
    if (position !== undefined) node.scrollTop = position;
    pinned.current = position === undefined || node.scrollTop + node.clientHeight >= node.scrollHeight - 24;
  }, [id]);

  useLayoutEffect(() => {
    const node = scroll.current;
    if (node && pinned.current) node.scrollTop = node.scrollHeight;
  }, [messages, thinkingText]);

  return (
    <div ref={scroll} className="flex min-h-16 flex-1 flex-col gap-2 overflow-auto p-(--card-pad) focus-visible:[--focus-outline-offset:-2px] [&>:first-child]:mt-auto"
      role="log" tabIndex={0} aria-label="Transcript"
      onScroll={(event) => {
        const node = event.currentTarget;
        pinned.current = node.scrollTop + node.clientHeight >= node.scrollHeight - 24;
        if (pinned.current) transcriptPositions.delete(id);
        else transcriptPositions.set(id, node.scrollTop);
      }}>
      {visible.length === 0 ? <p className="my-auto p-(--card-pad) text-center text-secondary-text">Send a message to start the conversation.</p> :
        visible.map((message, index) => {
          const status = message.status ?? 'final';
          const excluded = status !== 'partial' && !isModelContextMessage(message);
          return (
            <Fragment key={chatMessageKey(message, index)}>
              {index === thinkingIndex && (thinking || thinkingText !== '') && (
                <Collapsible className="w-full max-w-[min(84%,72ch)] flex-none self-start rounded-sm border border-(--hairline) bg-raised px-3 py-2 text-xs text-secondary-text">
                  <CollapsibleTrigger className="group/thinking block w-full cursor-pointer text-left">
                    <span className="list-inside list-item [list-style-type:disclosure-closed] group-data-[panel-open]/thinking:[list-style-type:disclosure-open]">
                      <strong>Thinking</strong> {thinkingText ? '· Reasoning details' : '· No reasoning tokens received'}
                    </span>
                  </CollapsibleTrigger>
                  {thinkingText && <CollapsibleContent render={<pre />} hiddenUntilFound
                    className="mt-1.5 max-h-44 overflow-auto wrap-anywhere whitespace-pre-wrap leading-[1.55]">{thinkingText}</CollapsibleContent>}
                </Collapsible>
              )}
              <article data-role={message.role} data-status={status} className={cn(
                'max-w-[min(84%,72ch)] flex-none self-start rounded-sm border border-(--hairline) bg-raised px-3 py-2',
                'data-[role=user]:self-end data-[role=user]:border-[color-mix(in_srgb,var(--accent)_25%,transparent)]',
                'data-[role=user]:bg-[color-mix(in_srgb,var(--accent)_7%,var(--surface))] data-[role=user]:data-[status=final]:[box-shadow:inset_-3px_0_var(--accent)]',
                'data-[status=error]:[box-shadow:inset_2px_0_var(--danger)] data-[status=interrupted]:[box-shadow:inset_2px_0_var(--danger)]',
                'data-[status=partial]:[box-shadow:inset_2px_0_var(--accent)]',
              )}>
                <header className="mb-1 flex flex-wrap gap-x-3 gap-y-1 text-xs leading-[inherit] text-secondary-text">
                  <strong>{message.role === 'assistant' ? 'Assistant' : message.role === 'user' ? 'You' : message.role}</strong>
                  <Badge variant="outline" className="h-auto rounded-none border-0 p-0 font-normal whitespace-normal leading-[inherit] text-secondary-text">
                    {status}{excluded && ' · Excluded from model context'}
                  </Badge>
                </header>
                <p className="wrap-anywhere whitespace-pre-wrap leading-[1.55]">{message.content || (status === 'partial' ? 'Waiting for first token…' : 'No visible content.')}</p>
              </article>
            </Fragment>
          );
        })}
    </div>
  );
}

function ChatBanner({ as, ...props }: {
  as?: 'section' | 'p';
  children: ReactNode;
  'aria-label'?: string;
  role?: 'alert' | 'status';
}) {
  const Element = as ?? 'section';
  return <Element {...props}
    className="mx-(--card-pad) mt-2.5 grid gap-2 rounded-sm bg-[color-mix(in_srgb,var(--warning)_10%,transparent)] p-2.5 text-sm leading-[inherit] [box-shadow:inset_2px_0_var(--warning)]" />;
}

function ChatRunnerBanner({ api, actions, availability, hasMainRunner }: {
  api: ApiClient;
  actions: RunnerActions;
  availability: RunnerAvailability;
  hasMainRunner: boolean;
}) {
  const runner = availability.runner;
  const operation = runner ? actions.operations.get(runner.id) : undefined;
  const task = runner ? actions.taskFor(runner.id) : undefined;
  const starting = !!runner && actions.busy(runner.id) && (operation?.action === 'start' || task?.kind === 'runnerStart');
  const startError = operation?.action === 'start' && operation.status === 'error' ? operation.message : undefined;
  if (availability.state === 'ready' && !starting && !startError) return null;
  const detail = availability.state === 'unselected' ? 'Choose a Main runner.' : availability.detail;
  return (
    <ChatBanner aria-label="Runner availability">
      <p role="status">{detail}</p>
      {availability.state !== 'ready' && <div className="flex flex-wrap gap-2">
        {runner && (availability.state === 'stopped' || availability.state === 'unready') &&
          (starting || canRunnerAction(runner, 'start')) && (
            <Button variant="outline" size="sm" disabled={actions.busy(runner.id) || actions.routeBusy(runner.role)}
              onClick={() => actions.request('start', runner)}>Start</Button>
          )}
        <Button variant="outline" size="sm" onClick={() => openNewRunner({ role: 'main' })}>
          {hasMainRunner ? 'Launch another' : 'Launch a runner'}
        </Button>
      </div>}
      {starting && runner && <RunnerProgress api={api} actions={actions} id={runner.id} />}
      {runner && <InlineError message={startError} onDismiss={() => actions.dismiss(runner.id)} />}
    </ChatBanner>
  );
}

function RenameChat({ session, trigger, rename, onClose }: {
  session: ChatSession;
  trigger: HTMLElement;
  rename: (id: string, name: string) => Promise<void>;
  onClose: () => void;
}) {
  const input = useRef<HTMLInputElement>(null);
  const submitting = useRef(false);
  const [label, setLabel] = useState(session.label);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const value = label.trim();
    if (!value || submitting.current) return;
    submitting.current = true;
    setPending(true);
    setError(undefined);
    try {
      await rename(session.id, value);
      onClose();
    } catch (cause) {
      setError(feedbackError(cause, 'The chat name could not be saved.'));
    }
    submitting.current = false;
    setPending(false);
  }

  return (
    <Dialog open onOpenChange={(open) => { if (!open) onClose(); }}>
      <DialogContent showCloseButton={false} initialFocus={input} finalFocus={() => trigger}>
        <form className="flex flex-col gap-4" onSubmit={submit}>
          <DialogHeader><DialogTitle>Rename chat</DialogTitle></DialogHeader>
          <Field>
            <FieldLabel htmlFor="chat-rename-label">Session label</FieldLabel>
            <Input id="chat-rename-label" ref={input} value={label} required disabled={pending}
              onChange={(event) => { setLabel(event.currentTarget.value); setError(undefined); }} />
          </Field>
          <InlineError message={error} onDismiss={() => setError(undefined)} />
          <DialogFooter>
            <DialogClose render={<Button variant="outline" />}>Cancel</DialogClose>
            <Button type="submit" disabled={pending || !label.trim()}>Save name</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

type ChatDialog = { action: 'rename'; session: ChatSession; trigger: HTMLElement } |
  { action: 'close' | 'clear'; session: ChatSession };

export function Chat({ api, baseOrigin, projection, runnerQueryError, actions, fromSetup }: {
  fromSetup?: boolean;
  api: ApiClient;
  baseOrigin: string;
  projection?: Pick<WorkspaceSnapshot, 'runners' | 'routes'>;
  runnerQueryError?: Error | null;
  actions: RunnerActions;
}) {
  const chat = useChat(api, baseOrigin);
  const firstChatStarted = useRef(false);
  const createFirstChat = useEffectEvent(() => void chat.create().catch(() => undefined));
  const startFirstChat = needsFirstChat(fromSetup === true, chat.loading, chat.loadError, chat.sessions.length);
  useEffect(() => {
    if (!startFirstChat || firstChatStarted.current) return;
    firstChatStarted.current = true;
    createFirstChat();
  }, [startFirstChat]);
  const [dialog, setDialog] = useState<ChatDialog>();
  const [preparingDialog, setPreparingDialog] = useState(false);
  const focusAfterConfirm = useRef<string | true>(undefined);
  const composer = useRef<HTMLTextAreaElement>(null);
  const newChatButton = useRef<HTMLButtonElement>(null);
  const session = chat.session;
  const sessionId = session?.id;
  const allRunners = projection?.runners ?? emptyRunners;
  const runners = visibleRunners(allRunners);
  const eligible = runners.filter(chatRunnerEligible);
  const defaultRunner = mainChatRunner(runners, projection?.routes.main);
  const sessionDefault = defaultChatRunner(session, defaultRunner);
  const assignRunner = useEffectEvent((id: string, runner: Runner) => void chat.assignDefaultRunner(id, runner));
  useEffect(() => {
    if (sessionId && sessionDefault) assignRunner(sessionId, sessionDefault);
  }, [sessionId, sessionDefault]);
  const hiddenSelection = allRunners.some(({ id }) => id === session?.runnerId) && !runners.some(({ id }) => id === session?.runnerId);
  const displayedSession = hiddenSelection && session ? { ...session, runnerId: '' } : session;
  const runnerValue = displayedSession?.runnerId ?? '';
  const runnerItems = [{ value: '', label: 'Choose runner', disabled: true }];
  if (!hiddenSelection && session?.runnerId && !eligible.some(({ id }) => id === session.runnerId)) {
    runnerItems.push({ value: session.runnerId, label: `${session.runnerId} · unavailable`, disabled: true });
  }
  runnerItems.push(...eligible.map(({ id, state }) => ({ value: id, label: `${id} · ${state}`, disabled: false })));
  const availability = runnerAvailability(displayedSession, runners);
  const runner = availability.runner;
  const selectedRunner = runner ?? runners.find(({ id }) => id === session?.runnerId);
  const waitingForRunners = projection === undefined && !runnerQueryError;
  const ownGeneration = session !== undefined && session.id === chat.generatingSessionId;
  const anotherGeneration = !!chat.generatingSessionId && !ownGeneration;
  const canSend = !!session?.draft.trim() && availability.state === 'ready' && !chat.generatingSessionId && !chat.unsavedReply;
  const removeDialog = () => setDialog((current) => current === dialog ? undefined : current);
  useLayoutEffect(() => {
    if (!focusAfterConfirm.current || dialog || focusAfterConfirm.current === sessionId) return;
    (composer.current ?? newChatButton.current)?.focus();
    focusAfterConfirm.current = undefined;
  }, [dialog, sessionId]);
  const newChat = (
    <Button ref={newChatButton} type="button" size="sm" variant="outline" disabled={chat.sessionBusy || chat.loading || waitingForRunners}
      onClick={() => void chat.create().catch(() => undefined)}>
      <MessageSquarePlus data-icon="inline-start" aria-hidden="true" />New chat
    </Button>
  );

  async function openDestructiveDialog(action: 'clear' | 'close', id: string) {
    setPreparingDialog(true);
    const current = await chat.prepareDestructiveChange(id).catch(() => undefined);
    if (current) setDialog({ action, session: current });
    setPreparingDialog(false);
  }

  function send() {
    if (session && runner && canSend) void chat.send(session.id, runner).catch(() => undefined);
  }

  return (
    <section className="flex h-full min-h-0 flex-col gap-3" aria-label="Chat workspace">
      {chat.loadError && <section className="glass-card flex items-center justify-between gap-2 px-(--card-pad) py-2">
        <p role="alert">{chat.loadError}</p>
        <Button variant="outline" size="sm" onClick={chat.retry}>Retry</Button>
      </section>}
      {session && <nav className="glass-card flex items-center justify-between gap-2 px-(--card-pad) py-2" aria-label="Conversation tabs">
        <ol className="flex min-w-0 items-center gap-1.5 overflow-auto p-0.5">
          {chat.sessions.map((item) => <li key={item.id} data-selected={item.id === chat.selectedId}
            className="flex flex-none items-center rounded-sm border border-(--hairline) p-0.5 data-[selected=true]:border-(--border-strong) data-[selected=true]:bg-(--selected)">
            <Button type="button" size="sm" variant={item.id === chat.selectedId ? 'secondary' : 'ghost'}
              aria-current={item.id === chat.selectedId ? 'page' : undefined} className="block max-w-52 truncate" title={item.label}
              onClick={() => void chat.select(item.id).catch(() => undefined)}>{item.label}</Button>
            <Button type="button" size="icon-xs" variant="ghost" aria-label={`Rename ${item.label}`}
              onClick={(event) => setDialog({ action: 'rename', session: item, trigger: event.currentTarget })}>
              <Pencil aria-hidden="true" />
            </Button>
            <Button type="button" size="icon-xs" variant="ghost" aria-label={`Close ${item.label}`}
              disabled={preparingDialog || chat.generatingSessionId === item.id}
              onClick={() => void openDestructiveDialog('close', item.id)}><Trash2 aria-hidden="true" /></Button>
          </li>)}
        </ol>
        {newChat}
      </nav>}
      {session ? (
        <div className="grid min-h-0 flex-1 grid-cols-[minmax(0,1fr)_minmax(14rem,28%)] gap-3">
          <section className="glass-card flex min-h-0 min-w-0 flex-col overflow-auto" aria-label="Conversation">
            <header className="flex items-center justify-between gap-2 border-b border-(--hairline) px-(--card-pad) py-2.5">
              <h2 className="min-w-0 truncate font-display text-base font-semibold">{session.label}</h2>
              <div className="flex max-w-[65%] min-w-0 items-center gap-2">
                <FieldLabel id="chat-runner-label" htmlFor="chat-runner">Runner</FieldLabel>
                <Select items={runnerItems} disabled={!projection} value={runnerValue}
                  onValueChange={(id) => {
                    if (!id || id === runnerValue) return;
                    const target = eligible.find((candidate) => candidate.id === id);
                    if (target) chat.edit(session.id, chatRunnerPatch(id, target.runtime));
                  }}>
                  <SelectTrigger id="chat-runner" aria-labelledby="chat-runner-label" aria-invalid={!!chat.settingsErrors?.runnerId}
                    className="max-w-[min(16rem,100%)] min-w-0">
                    <SelectValue className="block! min-w-0 truncate" />
                  </SelectTrigger>
                  <SelectContent alignItemWithTrigger={false}>
                    <SelectGroup>
                      {runnerItems.map(({ value, label, disabled }) => <SelectItem key={value} value={value} disabled={disabled}>{label}</SelectItem>)}
                    </SelectGroup>
                  </SelectContent>
                </Select>
                {availability.state !== 'unselected' && <RunnerBadge value={selectedRunner?.state ?? availability.state} />}
              </div>
            </header>
            <InlineError message={chat.settingsErrors?.runnerId} onDismiss={() => chat.dismissSettingsError('runnerId')} />
            {projection ? <ChatRunnerBanner api={api} actions={actions} availability={availability} hasMainRunner={eligible.length > 0} /> :
              <ChatBanner as="p" role={runnerQueryError ? 'alert' : 'status'}>
                {runnerQueryError ? feedbackError(runnerQueryError, 'Runner status could not be loaded.') : 'Checking runners…'}
              </ChatBanner>}
            <ChatTranscript key={session.id} id={session.id} messages={session.messages}
              thinking={session.thinking} thinkingText={session.thinkingText} />
            <form className="grid gap-2 border-t border-(--hairline) bg-card px-(--card-pad) py-2.5"
              onSubmit={(event) => { event.preventDefault(); send(); }}>
              <Field>
                <FieldLabel htmlFor="chat-message">Message</FieldLabel>
                <ChatTextarea ref={composer} id="chat-message" rows={3} value={session.draft}
                  disabled={ownGeneration} aria-describedby="chat-composer-help"
                  onChange={(event) => chat.edit(session.id, { draft: event.currentTarget.value })}
                  onKeyDown={(event) => {
                    if (event.key !== 'Enter' || event.shiftKey || event.nativeEvent.isComposing) return;
                    event.preventDefault();
                    send();
                  }} />
              </Field>
              {chat.error && <p role="alert" className="text-sm text-destructive">{chat.error}</p>}
              {chat.unsavedReply && <div className="flex flex-wrap items-center gap-2">
                <p role="alert" className="text-sm text-destructive">Reply not saved. {chat.unsavedReply.error}</p>
                <Button type="button" variant="outline" size="sm" disabled={chat.unsavedReply.retrying}
                  onClick={() => void chat.retrySave(session.id)}>Retry save</Button>
              </div>}
              {anotherGeneration && <p role="status" className="text-sm text-muted-foreground">Another chat is generating a reply.</p>}
              <div className="flex items-center justify-between gap-2">
                <p className="text-xs text-muted-foreground" id="chat-composer-help">
                  Enter to send · Shift Enter for a new line
                  {session.messages.length > MAX_CHAT_MESSAGES && ` · Showing ${MAX_CHAT_MESSAGES} of ${session.messages.length}`}
                </p>
                <div className="flex gap-2">
                  <Button type="button" variant="outline" size="sm" disabled={preparingDialog || ownGeneration || session.messages.length === 0}
                    onClick={() => void openDestructiveDialog('clear', session.id)}>Clear</Button>
                  {ownGeneration ? (
                    <Button type="button" variant="destructive" size="sm" onClick={() => chat.abort(session.id)}>
                      <Square data-icon="inline-start" aria-hidden="true" />Abort
                    </Button>
                  ) : (
                    <Button type="submit" size="sm" disabled={!canSend}><Send data-icon="inline-start" aria-hidden="true" />Send</Button>
                  )}
                </div>
              </div>
            </form>
          </section>
          <ChatGeneration session={session} runtime={selectedRunner?.runtime.toLowerCase()}
            errors={chat.settingsErrors} dismissError={chat.dismissSettingsError} onEdit={(patch) => chat.edit(session.id, patch)} />
        </div>
      ) : (
        <div className="glass-card flex flex-col items-center gap-2 p-(--card-pad) text-center text-secondary-text">
          <p role="status">{chat.loading ? 'Loading chat sessions…' : chat.loadError ? 'Chat unavailable' : 'Create a chat to start a conversation.'}</p>
          {newChat}
          {chat.error && <p role="alert" className="text-sm text-destructive">{chat.error}</p>}
        </div>
      )}
      {dialog?.action === 'rename' && <RenameChat key={dialog.session.id} session={dialog.session}
        trigger={dialog.trigger} rename={chat.rename} onClose={removeDialog} />}
      {dialog && dialog.action !== 'rename' && <ConfirmDialog open onOpenChange={(open) => { if (!open) removeDialog(); }}
        title={dialog.action === 'clear' ? 'Clear transcript?' : `Close ${dialog.session.label}?`}
        effect={dialog.action === 'clear' ? 'This deletes the messages and thinking details in this chat.' :
          'This removes the session and its transcript.'}
        confirm={dialog.action === 'clear' ? 'Clear' : 'Close chat'}
        onConfirm={async () => {
          if (dialog.action === 'clear') await chat.clear(dialog.session.id, dialog.session.revision);
          else {
            await chat.close(dialog.session.id, dialog.session.revision);
            transcriptPositions.delete(dialog.session.id);
          }
          focusAfterConfirm.current = dialog.action === 'close' ? dialog.session.id : true;
        }} />}
    </section>
  );
}

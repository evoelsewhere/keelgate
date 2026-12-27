'use client';

/**
 * @tier 3 — dashboard-shell-scoped. The search of the console: a page, an agent, a recent run, a
 * trigger or an action, picked with the keyboard. ⌘K opens it anywhere (Ctrl K elsewhere), as do the
 * buttons in the sidebar and, on a phone, in the top bar.
 */

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  useSyncExternalStore,
  type ReactNode,
} from 'react';
import { useRouter } from 'next/navigation';
import {
  Button,
  Combobox,
  ComboboxEmpty,
  ComboboxGroup,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
  Icon,
  Modal,
  ModalAccessibleTitle,
  Stack,
  Text,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  type IconName,
} from '@keelgate/hades';
import { AgentAvatar, RUN_AVATAR_STATE, RUN_STATE_DISPLAY } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type {
  AgentType,
  RunsPageResponse,
  RunWithAttribution,
  TriggerList,
} from '@keelgate/shared/api';
import { runTitle } from '../agents/_types';
import { useHasScope, useTenantLocked } from './permissions-provider';
import { useNav } from './use-nav';

const RUNS_READ = '30';
/** Runs offered before anything is typed. */
const RUNS_FIRST = 5;

// ── Opening ───────────────────────────────────────────────────────────────────

const JumpToContext = createContext<() => void>(() => {});

/** Holds the search and its key. Wrap the shell in it once. */
export function JumpToProvider({ children }: { children: ReactNode }) {
  const [open, setOpen] = useState(false);
  const show = useCallback(() => setOpen(true), []);

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key.toLowerCase() !== 'k' || !(event.metaKey || event.ctrlKey)) return;
      if (event.altKey || event.shiftKey || event.defaultPrevented) return;
      // On a Mac Ctrl K deletes to the end of the line, so it is left to the field.
      if (isMac() && !event.metaKey) return;
      event.preventDefault();
      setOpen((was) => {
        // Another dialog on the screen keeps the keyboard.
        if (!was && document.querySelector('[role=dialog][data-state=open]')) return was;
        return !was;
      });
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, []);

  return (
    <JumpToContext.Provider value={show}>
      {children}
      <Modal open={open} onClose={() => setOpen(false)} size="xl">
        <ModalAccessibleTitle>Jump to</ModalAccessibleTitle>
        <JumpTo onDone={() => setOpen(false)} />
      </Modal>
    </JumpToContext.Provider>
  );
}

const isMac = () => /Mac|iPhone|iPad/.test(navigator.platform);
const never = () => () => {};

/** The key as this keyboard names it; the server cannot know, so it renders none. */
function useShortcut(): string | null {
  return useSyncExternalStore(
    never,
    () => (isMac() ? '⌘K' : 'Ctrl K'),
    () => null,
  );
}

/** `field` looks like the search it opens; `icon` is for the rail and the phone's top bar. */
export function JumpToButton({ form }: { form: 'field' | 'icon' }) {
  const show = useContext(JumpToContext);
  const shortcut = useShortcut();
  if (form === 'icon') {
    return (
      <Stack align="center">
        <Tooltip>
          <TooltipTrigger asChild>
            <Button variant="ghost" size="icon" aria-label="Jump to" onClick={show}>
              <Icon name="search" />
            </Button>
          </TooltipTrigger>
          <TooltipContent side="right">
            {shortcut ? `Jump to (${shortcut})` : 'Jump to'}
          </TooltipContent>
        </Tooltip>
      </Stack>
    );
  }
  return (
    <Button variant="field" size="sm" fullWidth onClick={show}>
      <Stack direction="horizontal" align="center" gap="snug" grow>
        <Icon name="search" size="xs" />
        <Text as="span" size="supporting" color="muted">
          Jump to
        </Text>
        <Stack grow />
        {shortcut && (
          <Text as="span" size="micro" color="subtle" mono aria-hidden>
            {shortcut}
          </Text>
        )}
      </Stack>
    </Button>
  );
}

// ── What it finds ─────────────────────────────────────────────────────────────

/** Every word typed is somewhere in what the entry is called. The ids are not searched. */
function matches(_value: string, search: string, keywords: string[] = []): number {
  const text = keywords.join(' ').toLowerCase();
  return search
    .toLowerCase()
    .split(/\s+/)
    .every((word) => text.includes(word))
    ? 1
    : 0;
}

/** Reads a list when the search opens. A list that cannot be read is left out. */
function useList<B, T>(url: string | null, pick: (body: B) => T[]): T[] {
  const [list, setList] = useState<T[]>([]);
  useEffect(() => {
    if (url === null) return;
    let gone = false;
    fetch(url)
      .then((res) => (res.ok ? res.json() : Promise.reject(new Error(String(res.status)))))
      .then((body: B) => {
        if (!gone) setList(pick(body));
      })
      .catch(() => {});
    return () => {
      gone = true;
    };
  }, [url, pick]);
  return list;
}

const pickAgents = (body: { data: AgentType[] }) => body.data;
const pickRunList = (body: RunsPageResponse) => body.data;
const pickTriggers = (body: { data: TriggerList }) => body.data.triggers;
const RECENT_RUNS_URL = `${ApiRoute.runs.list()}?limit=${RUNS_READ}`;

/** The id of the entry that Enter picks. */
const HighlightContext = createContext('');

function Entry({
  id,
  words,
  icon,
  label,
  detail,
  onPick,
  always = false,
}: {
  id: string;
  /** What a search finds it by. */
  words: string[];
  icon: ReactNode;
  label: string;
  detail?: string;
  onPick: () => void;
  /** Stays in the list whatever is typed. */
  always?: boolean;
}) {
  // The list's own highlight is the colour of the dialog in the light theme, and here the keyboard
  // needs it: this is the grey of the sidebar's current place.
  const highlighted = useContext(HighlightContext) === id;
  return (
    <ComboboxItem
      value={id}
      keywords={words}
      onSelect={onPick}
      forceMount={always}
      style={
        highlighted
          ? { backgroundColor: 'color-mix(in oklch, var(--color-foreground) 7%, transparent)' }
          : undefined
      }
    >
      <Stack align="center" justify="center" shrink style={{ width: 24, height: 24 }}>
        {icon}
      </Stack>
      <Text as="span" size="supporting" weight="emphasis" truncate>
        {label}
      </Text>
      {detail && (
        <Text as="span" size="caption" color="muted" style={{ whiteSpace: 'nowrap' }}>
          {detail}
        </Text>
      )}
    </ComboboxItem>
  );
}

const symbol = (name: IconName) => <Icon name={name} size="sm" color="muted" />;

function JumpTo({ onDone }: { onDone: () => void }) {
  const router = useRouter();
  const { groups } = useNav();
  const [search, setSearch] = useState('');
  const [highlighted, setHighlighted] = useState('');
  const typed = search.trim();

  const places = useMemo(() => groups.flatMap((group) => group.places), [groups]);
  const opens = (href: string) =>
    places.some((place) => place.pages.some((page) => page.href === href));
  const agents = useList(
    opens(APP_ROUTES.agents.list) ? ApiRoute.agentTypes.list() : null,
    pickAgents,
  );
  const runs = useList(opens(APP_ROUTES.runs) ? RECENT_RUNS_URL : null, pickRunList);
  const triggers = useList(
    opens(APP_ROUTES.triggers) ? ApiRoute.triggers.list({}) : null,
    pickTriggers,
  );
  const mayWrite = useHasScope('agents:types:write');
  const locked = useTenantLocked();
  const mayBuild = mayWrite && !locked;

  const go = (href: string) => () => {
    onDone();
    router.push(href);
  };

  const runEntry = (run: RunWithAttribution) => {
    const slug = run.agent_slug ?? run.agent_type_id;
    const agent = run.agent_name ?? slug;
    const title = runTitle({ summary: run.summary ?? null, state: run.state }).text;
    const state = RUN_STATE_DISPLAY[run.state]?.label ?? run.state;
    return (
      <Entry
        key={run.id}
        id={`run:${run.id}`}
        words={[title, agent, slug, run.id]}
        icon={<AgentAvatar slug={slug} size={22} state={RUN_AVATAR_STATE[run.state]} />}
        label={title}
        detail={`${agent}, ${state.toLowerCase()}`}
        onPick={go(APP_ROUTES.agents.run(slug, run.id))}
      />
    );
  };

  return (
    <HighlightContext value={highlighted}>
      <Stack padding="snug" style={{ height: 'min(28rem, 70dvh)' }}>
        <Combobox
          label="Jump to a page, agent, run or trigger"
          filter={matches}
          loop
          value={highlighted}
          onValueChange={setHighlighted}
        >
          <ComboboxInput
            value={search}
            onValueChange={setSearch}
            placeholder="Page, agent, run or trigger"
          />
          <ComboboxList label="Results">
            <ComboboxEmpty>Nothing here has that name.</ComboboxEmpty>
            {typed !== '' && agents.length > 0 && (
              <ComboboxGroup heading="Agents">
                {agents.map((agent) => (
                  <Entry
                    key={agent.id}
                    id={`agent:${agent.id}`}
                    words={[agent.name, agent.slug]}
                    icon={<AgentAvatar slug={agent.slug} size={22} />}
                    label={agent.name}
                    onPick={go(APP_ROUTES.agents.detail(agent.slug))}
                  />
                ))}
              </ComboboxGroup>
            )}
            {runs.length > 0 && (
              <ComboboxGroup heading="Recent runs">
                {(typed === '' ? runs.slice(0, RUNS_FIRST) : runs).map(runEntry)}
              </ComboboxGroup>
            )}
            {typed !== '' && triggers.length > 0 && (
              <ComboboxGroup heading="Triggers">
                {triggers.map((trigger) => (
                  <Entry
                    key={trigger.id}
                    id={`trigger:${trigger.id}`}
                    words={[trigger.name]}
                    icon={symbol('zap')}
                    label={trigger.name}
                    {...(!trigger.enabled && { detail: 'Off' })}
                    onPick={go(APP_ROUTES.trigger(trigger.id))}
                  />
                ))}
              </ComboboxGroup>
            )}
            <ComboboxGroup heading="Pages">
              {places.flatMap((place) =>
                place.pages.map((page, i) => (
                  <Entry
                    key={page.id}
                    id={`page:${page.id}`}
                    words={[page.label, place.label, place.formerly ?? '']}
                    icon={symbol(place.icon)}
                    label={page.label}
                    {...((i > 0 || page.label !== place.label) && { detail: place.label })}
                    onPick={go(page.href)}
                  />
                )),
              )}
            </ComboboxGroup>
            {mayBuild && (
              <ComboboxGroup heading="Actions">
                <Entry
                  id="action:new-agent"
                  words={['New agent', 'create']}
                  icon={symbol('plus')}
                  label="New agent"
                  onPick={go(APP_ROUTES.agents.new)}
                />
              </ComboboxGroup>
            )}
            {typed !== '' && opens(APP_ROUTES.runs) && (
              // Always there: older runs are not in the list above.
              <ComboboxGroup forceMount>
                <Entry
                  always
                  id="action:search-runs"
                  words={[]}
                  icon={symbol('search')}
                  label={`Search all runs for "${typed}"`}
                  onPick={go(`${APP_ROUTES.runs}?${new URLSearchParams({ q: typed }).toString()}`)}
                />
              </ComboboxGroup>
            )}
          </ComboboxList>
        </Combobox>
      </Stack>
    </HighlightContext>
  );
}

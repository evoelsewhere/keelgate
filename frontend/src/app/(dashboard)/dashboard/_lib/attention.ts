// What the "Needs attention" widget lists: everything a person has to deal with, from the runs,
// triggers, integrations and budgets they may read, the most urgent kind first.

import { APP_ROUTES } from '@keelgate/lib/routing';
import type {
  AgentBudgetStatus,
  Integration,
  RunWithAttribution,
  Trigger,
} from '@keelgate/shared/api';
import { runTitle } from '../../agents/_types';
import { usedShare } from '../../agents/_lib/spend';

export interface AttentionItem {
  id: string;
  tone: 'degraded' | 'error';
  title: string;
  detail: string;
  href: string;
  /** The agent it is about, drawn as its avatar. */
  agentSlug?: string;
  /** When it happened, when that is known. */
  at?: string;
  /** The runs it is one of, where it is a run. */
  run?: 'waiting' | 'failed';
}

export interface AttentionSources {
  waiting?: RunWithAttribution[] | undefined;
  failed?: RunWithAttribution[] | undefined;
  triggers?: Trigger[] | undefined;
  integrations?: Integration[] | undefined;
  budgets?: AgentBudgetStatus[] | undefined;
}

/** A failed run needs a look for this long. */
export const FAILED_FOR_MS = 86_400_000;
/** The share of a limit from which a budget is worth a look. */
const BUDGET_SHARE = 0.8;

const endedAt = (r: RunWithAttribution) => r.completed_at ?? r.updated_at;

function runItem(r: RunWithAttribution, tone: AttentionItem['tone'], what: string): AttentionItem {
  const slug = r.agent_slug ?? r.agent_type_id;
  return {
    id: `run:${r.id}`,
    tone,
    title: runTitle({ summary: r.summary ?? null, state: r.state }).text,
    detail: `${r.agent_name ?? 'An agent'} ${what}`,
    href: APP_ROUTES.agents.run(slug, r.id),
    agentSlug: slug,
    at: tone === 'error' ? endedAt(r) : r.updated_at,
    run: tone === 'error' ? 'failed' : 'waiting',
  };
}

function budgetItems(budgets: AgentBudgetStatus[]): AttentionItem[] {
  return budgets.flatMap((b): AttentionItem[] => {
    const [closest] = b.windows
      .map((w) => ({ cadence: w.cadence, share: usedShare(w.spend_usd, w.limit_usd) }))
      .sort((x, y) => y.share - x.share);
    if (!closest || closest.share < BUDGET_SHARE) return [];
    const spent = closest.share >= 1;
    return [
      {
        id: `budget:${b.agent_slug}`,
        tone: spent ? 'error' : 'degraded',
        title: spent
          ? `${b.agent_slug} has spent its ${closest.cadence} budget`
          : `${b.agent_slug} has used ${Math.round(closest.share * 100)}% of its ${closest.cadence} budget`,
        detail: spent ? 'New requests are refused until it resets' : 'Agent budget',
        href: APP_ROUTES.agents.detail(b.agent_slug),
        agentSlug: b.agent_slug,
      },
    ];
  });
}

export function attentionItems(sources: AttentionSources, now: number): AttentionItem[] {
  const { waiting = [], failed = [], triggers = [], integrations = [], budgets = [] } = sources;
  return [
    ...waiting.map((r) => runItem(r, 'degraded', 'waits for a reply')),
    ...triggers
      .filter((t) => t.auto_paused_at && !t.enabled)
      .map((t): AttentionItem => ({
        id: `trigger:${t.id}`,
        tone: 'error',
        title: `${t.name} paused itself`,
        detail: 'Its runs kept failing to start',
        href: APP_ROUTES.trigger(t.id),
        at: t.auto_paused_at!,
      })),
    ...integrations
      .filter((i) => i.fault)
      .map((i): AttentionItem => ({
        id: `integration:${i.name}`,
        tone: i.fault!.kind === 'failing' ? 'error' : 'degraded',
        title: i.display_name || i.name,
        detail: i.fault!.reason,
        href: APP_ROUTES.integrations.detail(i.name),
      })),
    ...budgetItems(budgets),
    ...failed
      .filter((r) => now - Date.parse(endedAt(r)) < FAILED_FOR_MS)
      .map((r) =>
        runItem(r, 'error', r.state === 'budget_exhausted' ? 'stopped at its budget' : 'failed'),
      ),
  ];
}

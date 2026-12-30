'use client';

/**
 * @tier 3 · run-page-scoped. "Save as case" on a run that has ended: opens the form of a case with the
 * run's first message, for the person to edit. Nothing is saved without them.
 */

import { useState } from 'react';
import Link from 'next/link';
import { Anchor, Button, Icon, Text } from '@keelgate/hades';
import { EvalCaseEditor } from '@keelgate/app/(dashboard)/agents/[slug]/_components/eval-case-editor';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { useRunContext } from '../_context/run-context';
import { ENDED } from '../_lib/run-view';

/** The hidden agent that keelgate-agents runs comparisons with. Its runs are no real work. */
const TRIAL_AGENT = /^trial-[0-9a-f]{20}$/;

export function SaveCase() {
  const { agentType, runState, run, turns } = useRunContext();
  const [open, setOpen] = useState(false);
  const [saved, setSaved] = useState(false);
  // An agent that works with a person's access cannot be tried.
  const mayTry =
    !!agentType?.can_edit &&
    agentType.identity_mode !== 'delegated' &&
    !TRIAL_AGENT.test(agentType.slug);
  // The first message is gone with the record, and a case needs one.
  if (run?.record_deleted_at) return null;
  if (!agentType || !run || !mayTry || runState === null || !ENDED.has(runState)) return null;

  if (saved)
    return (
      <Text size="caption" color="muted" role="status">
        Saved as a case.{' '}
        <Anchor asChild size="inherit">
          <Link href={`${APP_ROUTES.agents.detail(agentType.slug)}?tab=evals`}>Open evals</Link>
        </Anchor>
      </Text>
    );
  const first = turns.find((t) => t.type === 'human');
  return (
    <>
      <Button size="sm" variant="ghost" onClick={() => setOpen(true)}>
        <Icon name="flask" size="2xs" label="" />
        Save as case
      </Button>
      {open && (
        <EvalCaseEditor
          agentTypeId={agentType.id}
          from={{ runId: run.id, message: first?.content ?? '' }}
          onClose={() => setOpen(false)}
          onSaved={() => {
            setOpen(false);
            setSaved(true);
          }}
        />
      )}
    </>
  );
}

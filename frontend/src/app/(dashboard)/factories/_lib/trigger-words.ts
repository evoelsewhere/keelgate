// What a trigger waits for, in words. It says only what the trigger's own settings hold.

import { chatEventLabel } from '../../triggers/_lib/chat';
import type { TriggerRow } from '../../triggers/_types';

/** "A pull request gets the label" and `stage:build`. */
export interface TriggerWords {
  text: string;
  /** The value that the sentence ends in, shown as code. */
  value?: string;
}

const THING: Record<string, string> = {
  issues: 'An issue',
  pull_request: 'A pull request',
  issue_comment: 'A comment',
  pull_request_review: 'A review',
  pull_request_review_comment: 'A comment on a diff',
  release: 'A release',
  Issue: 'An issue',
  Comment: 'A comment',
};

const DONE: Record<string, string> = {
  opened: 'is opened',
  reopened: 'is opened again',
  closed: 'is closed',
  created: 'is written',
  submitted: 'is submitted',
  published: 'is published',
  edited: 'is edited',
  synchronize: 'gets new commits',
  ready_for_review: 'is ready for review',
};

const listed = (values: string[] | undefined) => (values?.length ? values.join(' or ') : undefined);

function webhookWords(t: TriggerRow): TriggerWords {
  const thing = THING[t.eventType];
  if (!thing) return { text: 'The event', value: t.eventType || 'none' };
  const actions = t.matchCondition['action'] ?? [];
  const only = actions.length === 1 ? actions[0]! : null;
  const label = listed(t.matchCondition['label.name']);
  if (only === 'labeled' && label) return { text: `${thing} gets the label`, value: label };
  const assignee = listed(t.matchCondition['assignee.login']);
  if (only === 'assigned' && assignee) return { text: `${thing} is assigned to`, value: assignee };
  const reviewer = listed(t.matchCondition['requested_reviewer.login']);
  if (only === 'review_requested' && reviewer)
    return { text: `${thing} asks for a review by`, value: reviewer };
  const mention = listed(t.matchContains['comment.body']);
  if (mention) return { text: `${thing} contains`, value: mention };
  const done = actions.map((a) => DONE[a] ?? null);
  if (done.length > 0 && done.every((d) => d !== null)) {
    return { text: `${thing} ${done.join(' or ')}` };
  }
  return {
    text: actions.length > 0 ? 'The event' : `${thing} changes`,
    ...(actions.length > 0 && { value: `${t.eventType} ${actions.join(' or ')}` }),
  };
}

export function triggerWords(t: TriggerRow): TriggerWords {
  switch (t.kind) {
    case 'scheduled': {
      const { cronExpression, timezone } = t.scheduleConfig ?? {};
      if (!cronExpression) return { text: 'On a schedule' };
      return {
        text: 'On the schedule',
        value: `${cronExpression}${timezone ? ` ${timezone}` : ''}`,
      };
    }
    case 'manual':
      return { text: 'Somebody starts it' };
    case 'event':
      return { text: 'The event', value: t.eventType || 'none' };
    case 'webhook': {
      const chat = chatEventLabel(t.eventType);
      // An event that no chat sends comes back as its own name.
      return chat === t.eventType.replaceAll('_', ' ') ? webhookWords(t) : { text: chat };
    }
  }
}

/** One or two words for a node of the diagram: "issues", "schedule". */
export function triggerHint(t: TriggerRow): string {
  switch (t.kind) {
    case 'scheduled':
      return 'on a schedule';
    case 'manual':
      return 'by hand';
    default:
      return t.eventType.replaceAll('_', ' ');
  }
}

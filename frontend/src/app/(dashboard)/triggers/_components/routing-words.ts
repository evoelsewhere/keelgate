/** The words the console uses for the two routers and their confidence presets. */
import type { TriggerRouterKind, TriggerRoutingConfidence } from '@keelgate/shared/api';

export const ROUTER_NAME: Record<TriggerRouterKind, string> = {
  decision: 'A decision model chooses',
  chat: 'A language model chooses',
};

/** Text of a model or an upstream, where a word of any length may wrap. */
export const breakable = (text: string): string => text.replace(/\S{30}/gu, '$&\u200b');

export const PRESET_LABEL: Record<TriggerRoutingConfidence, string> = {
  strict: 'Strict',
  balanced: 'Balanced',
  loose: 'Loose',
};

/** The confidence words of a language model that each preset acts on. */
export const ACCEPTED_LEVELS: Record<TriggerRoutingConfidence, string> = {
  strict: 'high',
  balanced: 'high or medium',
  loose: 'any answer',
};

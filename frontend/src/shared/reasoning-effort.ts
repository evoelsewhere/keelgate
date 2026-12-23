/** How much a model thinks, as the console names it and keeps it across a change of model. */
import type { ModelObject, ReasoningEffort } from './api';

export const EFFORT_LABELS: Record<ReasoningEffort, string> = {
  low: 'Low',
  medium: 'Medium',
  high: 'High',
  xhigh: 'Extra high',
  max: 'Max',
};

/**
 * The effort to keep when the model changes. A level the new model does not take goes back to the
 * model's default (`''`) and is returned as `dropped`, so the person can be told.
 */
export function effortForModel(
  effort: ReasoningEffort | '',
  model: Pick<ModelObject, 'reasoning_efforts'> | undefined,
): { effort: ReasoningEffort | ''; dropped?: ReasoningEffort } {
  if (effort === '' || model?.reasoning_efforts?.includes(effort)) return { effort };
  return { effort: '', dropped: effort };
}

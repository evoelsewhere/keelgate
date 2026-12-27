/**
 * @tier 3 · triggers-scoped. Connecting a tool by its template: what the wizard
 * fills in from it, and the texts to paste with the new source's own values.
 */

import { isIconName, type IconName } from '@keelgate/hades';
import type { SourceTemplate, SourceTemplateTrigger } from '@keelgate/shared/api';

/** The value of a template's card, apart from every provider id. */
export function templateValue(id: string): string {
  return `template:${id}`;
}

/** The tool's mark; the bell for one this console does not have yet. */
export function templateIcon(template: SourceTemplate): IconName {
  return isIconName(template.icon) ? template.icon : 'bell';
}

/** Puts the address and the secret of the new source where a text asks for them. */
export function fillTemplate(text: string, address: string, secret: string): string {
  // Functions, as a replacement text gives $ a meaning of its own.
  return text.replaceAll('[[address]]', () => address).replaceAll('[[secret]]', () => secret);
}

/** The fields a template fills in, as the wizard names them. */
interface Filled {
  name: string;
  newSourceName: string;
  promptTemplate: string;
}

/** A template with the one of its triggers that is started from. */
export interface ChosenTemplate {
  template: SourceTemplate;
  trigger: SourceTemplateTrigger;
}

/** The chosen template and trigger; null when the source is set up by hand. */
export function chosenTemplate(
  template: SourceTemplate | null,
  triggerName: string,
): ChosenTemplate | null {
  const trigger = template?.triggers.find((t) => t.name === triggerName) ?? template?.triggers[0];
  return template === null || trigger === undefined ? null : { template, trigger };
}

const filledBy = (chosen: ChosenTemplate | null): Filled => ({
  name:
    chosen === null
      ? ''
      : `${chosen.template.id}-${chosen.trigger.event_type.startsWith('alert.') ? 'alerts' : 'events'}`,
  newSourceName: chosen?.template.id ?? '',
  promptTemplate: chosen?.trigger.prompt.trimEnd() ?? '',
});

/**
 * What the fields hold after a change from one template, or none, to another. What
 * a person typed stays; only a blank or what the last template filled in changes.
 */
export function refill(
  current: Filled,
  from: ChosenTemplate | null,
  to: ChosenTemplate | null,
): Filled {
  const [was, next] = [filledBy(from), filledBy(to)];
  const pick = (key: keyof Filled) =>
    current[key].trim() === '' || current[key] === was[key] ? next[key] : current[key];
  return {
    name: pick('name'),
    newSourceName: pick('newSourceName'),
    promptTemplate: pick('promptTemplate'),
  };
}

// An event and the values it changed, in words.

import type { DataTableFilterOption } from '@keelgate/hades';
import { bareType, eventSummary, principalName, resourceOf } from '../_types';
import type { KeelgateEvent } from '../_types';

const money = new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD' });

const CADENCE: Record<string, string> = { daily: 'a day', weekly: 'a week', monthly: 'a month' };

const amount = (limit: number, cadence: unknown) =>
  [money.format(limit), typeof cadence === 'string' ? CADENCE[cadence] : undefined]
    .filter(Boolean)
    .join(' ');

/**
 * A changed field's new value: text, or the items of a list. `entity` is the whole record, which
 * holds what a lone number needs, such as a budget's period.
 */
export function fieldWords(
  field: string,
  value: unknown,
  entity: Record<string, unknown>,
): string | string[] {
  if ((field === 'state' || field === 'status') && typeof value === 'string' && value !== '') {
    return fieldName(value);
  }
  if (field === 'budget') {
    if (value === null) return 'No budget';
    const budget = value as { limit_usd?: unknown; reset_cadence?: unknown };
    if (typeof budget.limit_usd === 'number') {
      return amount(budget.limit_usd, budget.reset_cadence);
    }
  }
  if (field.endsWith('_usd') && typeof value === 'number') {
    return amount(value, entity.reset_cadence);
  }
  // A bundle's skills and plugins read by name, not as records.
  if ((field === 'plugins' || field === 'skills') && Array.isArray(value)) {
    const names = value.map((item: { name?: string; path?: string } | string) =>
      typeof item === 'string' ? item : (item.name ?? item.path?.split('/').at(-1) ?? ''),
    );
    return names.length === 0 ? 'None' : names;
  }
  if (typeof value === 'boolean') return value ? 'On' : 'Off';
  if (Array.isArray(value) && value.every((v) => typeof v === 'string')) {
    return value.length === 0 ? 'None' : value;
  }
  if (typeof value === 'string') return value === '' ? 'None' : value;
  if (value === null || value === undefined) return 'None';
  if (typeof value === 'number') return value.toLocaleString('en-US');
  return JSON.stringify(value);
}

/** "delegation_required" reads as "Delegation required". */
export function fieldName(field: string): string {
  const words = field.replace(/_/g, ' ');
  return words.charAt(0).toUpperCase() + words.slice(1);
}

/** The types whose row says something about the one event that no list of types can. */
const TYPE_WORDS: Record<string, string> = {
  'identity.session.created': 'Signed in or agent session started',
  'identity.tenant.switched': 'Switched tenant',
  'identity.delegation.issued': 'Delegated to an agent',
  'inference.budget.threshold_crossed': 'Budget passed a warning level',
};

/** An event type in the words of the Event column. */
export function typeWords(type: string): string {
  return (
    TYPE_WORDS[bareType(type)] ??
    eventSummary({
      type,
      subject: '',
      data: { entity: {} },
      keelgateprincipaltype: 'USER',
    } as unknown as KeelgateEvent)
  );
}

/**
 * The choices of the Event filter, sorted by their words and found by their codes too. Two types of
 * the same words show their codes.
 */
export function typeOptions(types: string[]): DataTableFilterOption[] {
  const words = types.map((type) => ({ value: type, label: typeWords(type), keywords: type }));
  return words
    .map((o) =>
      words.some((other) => other.value !== o.value && other.label === o.label)
        ? { ...o, label: `${o.label} (${o.value})` }
        : o,
    )
    .sort((a, b) => a.label.localeCompare(b.label));
}

/** Verbs a person does to a thing, which make a sentence with the thing as its object. */
const ACTS = ['created', 'updated', 'deleted', 'revoked', 'issued'];

/** "Dev Operator updated grant grt_7f3a91c4", or who did what the title says. */
export function eventSentence(e: KeelgateEvent): string {
  const verb = bareType(e.type).split('.').pop() ?? '';
  // Signing in and a tenant switch have their own words.
  if (ACTS.includes(verb) && !e.type.startsWith('identity.') && !e.type.startsWith('agents.run.')) {
    const { kind, label } = resourceOf(e);
    return [principalName(e), verb, kind.toLowerCase(), label].filter(Boolean).join(' ');
  }
  return `By ${principalName(e)}`;
}

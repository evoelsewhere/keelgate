/**
 * What the console knows about connecting a provider with a form, as data: the steps in the other
 * system, the fields to bring back and the words for a refused value. The provider's pages change,
 * so each provider's text is in one file of this folder.
 */

import type { FormProvider } from '@keelgate/shared/api';

export interface SetupStep {
  text: string;
  /** A value to copy into the provider at this step. */
  copy?: { label: string; value: 'webhook_url' | 'callback_url' };
  /** The provider's page for this step. */
  link?: { label: string; href: string };
  /** Slack: the step carries the link that creates the app from its manifest. */
  createApp?: boolean;
  /** Needed only to let people link their accounts. */
  linking?: boolean;
}

/** The outside account a person names. Slack reads it from the token. */
export interface AccountField {
  name: 'group' | 'workspace' | 'site';
  label: string;
  hint: string;
  /** The value as it is sent, or null when it has the wrong form. */
  read: (typed: string) => string | null;
  problem: string;
}

export interface ProviderGuide {
  provider: FormProvider;
  /** One line in the chooser. */
  summary: string;
  steps: SetupStep[];
  account?: AccountField;
  /** A self-hosted system is named by its address. */
  selfHosted?: boolean;
  token: { label: string; hint: string; replace: string };
  /** The webhook secret. Absent for a provider that sends no events through its integration. */
  secret?: {
    label: string;
    hint: string;
    replace: string;
    problem: (value: string) => string | null;
  };
  client: { id: string; secret: string };
  /** The integration itself signs in with the client, whose secret is the token. No accounts are linked. */
  clientSignsIn?: boolean;
  /** Said under the tools switch, when not every edition has tools. */
  toolsNote?: string;
  /** A run shows how it went on the item that started it. */
  feedback: boolean;
  /** The link to the provider's page about a connected integration. */
  settingsLabel: string;
  /** What stays in the provider after a disconnect. */
  leftBehind: string;
  /** The words of a refusal that the common ones do not fit, by `field.reason`. */
  refusals: Partial<Record<string, string>>;
}

const PRINTABLE_SECRET = /^[\x21-\x7e]{16,256}$/;

export const printableSecretProblem = (value: string) =>
  PRINTABLE_SECRET.test(value) ? null : 'Use 16 to 256 letters, digits or symbols, with no spaces.';

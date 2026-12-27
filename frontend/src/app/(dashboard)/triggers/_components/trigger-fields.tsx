'use client';

/** @tier 3 — triggers-scoped. The two fields every kind's first step renders: the
 * trigger name and the prompt. Each kind supplies only its own hint, placeholder
 * and catalog, so the field markup, ids and constraints exist once and a surface
 * cannot render them differently by accident. The trigger detail modal uses the
 * name field too; its Prompt section renders `TemplateField` directly, because
 * the rail section is already titled "Prompt" and a second label would repeat it. */

import { FormField, Input, TemplateField } from '@keelgate/hades';
import type { TemplateCatalogEntry } from '@keelgate/hades';
import { MESSAGE_TEXT } from './message-target';

interface TriggerNameFieldProps {
  value: string;
  onChange: (name: string) => void;
  /** Where this name shows up, in the kind's own vocabulary. */
  hint: string;
  placeholder: string;
  disabled?: boolean;
  /** Marks the field as failing validation. */
  invalid?: boolean;
}

export function TriggerNameField({
  value,
  onChange,
  hint,
  placeholder,
  disabled,
  invalid,
}: TriggerNameFieldProps) {
  return (
    <FormField label="Trigger name" id="trigger-name" hint={hint} required>
      <Input
        id="trigger-name"
        mono
        value={value}
        disabled={disabled}
        onChange={(e) => onChange(e.target.value)}
        placeholder={placeholder}
        maxLength={128}
        filled={invalid ? 'danger' : undefined}
      />
    </FormField>
  );
}

interface PromptFieldProps {
  value: string;
  onChange: (prompt: string) => void;
  /** How this kind fills the prompt's fields at fire time. */
  hint: string;
  catalog: TemplateCatalogEntry[];
  /** The source has fields that the catalog does not list. */
  openCatalog?: boolean;
  /** Where the catalog's fields come from, shown above the token list. */
  catalogLabel?: string;
  placeholder: string;
  disabled?: boolean;
  /** The text of a message in place of a prompt, which may stay empty. */
  message?: boolean;
}

export function PromptField({
  value,
  onChange,
  hint,
  catalog,
  catalogLabel,
  openCatalog = false,
  placeholder,
  disabled,
  message = false,
}: PromptFieldProps) {
  const label = message ? MESSAGE_TEXT.label : 'Prompt';
  return (
    <FormField
      label={label}
      id="trigger-prompt"
      hint={message ? MESSAGE_TEXT.hint : hint}
      required={!message}
    >
      <TemplateField
        id="trigger-prompt"
        code
        aria-label={label}
        value={value}
        onChange={onChange}
        catalog={catalog}
        catalogLabel={catalogLabel}
        openCatalog={openCatalog}
        placeholder={message ? MESSAGE_TEXT.placeholder : placeholder}
        disabled={disabled}
      />
    </FormField>
  );
}

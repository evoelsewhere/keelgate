/** @tier 3 — model-gateway-scoped. Promote to src/components/ if a second feature needs this. */
import { FormField, Input } from '@keelgate/hades';

interface ProviderKeyFieldProps {
  label: string;
  hint?: string;
  value: string;
  onChange: (value: string) => void;
}

/**
 * The API key of a provider. The value lives only in the state of the form that
 * holds this field. The input has no name, so no form submission can carry it.
 */
export function ProviderKeyField({ label, hint, value, onChange }: ProviderKeyFieldProps) {
  return (
    <FormField label={label} {...(hint !== undefined && { hint })}>
      <Input
        type="password"
        mono
        autoComplete="off"
        spellCheck={false}
        value={value}
        onChange={(e) => onChange(e.target.value)}
      />
    </FormField>
  );
}

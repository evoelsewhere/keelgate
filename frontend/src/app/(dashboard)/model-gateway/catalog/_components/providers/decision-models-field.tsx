/** @tier 3 — model-gateway-scoped. Promote to src/components/ if a second feature needs this. */
import { FormField, Text, Textarea } from '@keelgate/hades';
import { canMarkDecisionModels } from '../../_utils/providers';

interface DecisionModelsFieldProps {
  apis: readonly string[];
  /** The models the endpoint itself marks as decision models. */
  marked?: readonly string[];
  value: string;
  onChange: (value: string) => void;
}

/** Names the decision models of an endpoint that serves other models too. */
export function DecisionModelsField({
  apis,
  marked = [],
  value,
  onChange,
}: DecisionModelsFieldProps) {
  if (!apis.includes('systemone')) return null;
  if (!canMarkDecisionModels(apis)) {
    return (
      <Text size="caption" color="muted">
        Every model of this endpoint is a decision model.
      </Text>
    );
  }
  const found = marked.length
    ? `The endpoint marks ${marked.length} already: ${marked.slice(0, 3).join(', ')}${marked.length > 3 ? ' and more' : ''}. `
    : '';
  return (
    <FormField
      label="Other decision models, one id per line (optional)"
      hint={`${found}Name the models it does not mark.`}
    >
      <Textarea mono rows={2} value={value} onChange={(e) => onChange(e.target.value)} />
    </FormField>
  );
}

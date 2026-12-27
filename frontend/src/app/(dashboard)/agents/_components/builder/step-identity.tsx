'use client';

/** @tier 3 — agents-scoped. Builder step 1: name, slug, description, identity model. */

import {
  FormField,
  Grid,
  Input,
  SectionHeading,
  Separator,
  Stack,
  Text,
  Textarea,
} from '@keelgate/hades';
import { useAgentBuilderContext } from '../../_context/agent-builder-context';
import { AGENT_SLUG_RULE, SLUG_RE } from '../../_hooks/use-agent-builder';
import { takesAgents } from '../../../factories/_lib/factory-words';
import { FactorySelect } from '../../../factories/_components/factory-select';
import { IdentityModeCards } from '../motif/identity-mode-cards';

export function StepIdentity() {
  const {
    fields,
    catalogues,
    setName,
    setSlug,
    normaliseSlug,
    setField,
    identityModeAccess,
    mayGeneral,
  } = useAgentBuilderContext();
  const { factories, status, errors } = catalogues;

  // Mode-qualified create permissions (agents:types:{mode}:write, resolved
  // with prefix covers so agents:types:write enables both). Until the scope
  // set loads, nothing is disabled; the backend check is authoritative.
  const disabledModes = {
    ...(identityModeAccess.loaded && !identityModeAccess.autonomous
      ? { autonomous: 'You do not have permission to create autonomous agents.' }
      : null),
    ...(identityModeAccess.loaded && !identityModeAccess.delegated
      ? { delegated: 'You do not have permission to create delegated agents.' }
      : null),
  };

  const slugInvalid = fields.slug !== '' && !SLUG_RE.test(fields.slug);

  return (
    <Stack gap="relaxed">
      <SectionHeading
        title="Identity"
        description="Every agent has its own identity. Access is checked before each action."
      >
        <Grid cols={{ base: 1, sm: 2 }} gap="comfortable">
          <FormField label="Display name" required>
            <Input
              value={fields.name}
              onChange={(e) => setName(e.target.value)}
              placeholder="Deployment Assistant"
              maxLength={128}
            />
          </FormField>
          <FormField label="Slug" required error={slugInvalid ? AGENT_SLUG_RULE : undefined}>
            <Input
              mono
              hasError={slugInvalid}
              value={fields.slug}
              onChange={(e) => setSlug(e.target.value)}
              onBlur={normaliseSlug}
              placeholder="deployment-assistant"
            />
          </FormField>
        </Grid>

        <FormField
          label="Description"
          hint="Optional. What this agent is responsible for, shown in the catalogue and on its identity card."
        >
          <Textarea
            value={fields.description}
            onChange={(e) => setField('description', e.target.value)}
            rows={2}
            placeholder="What this agent is responsible for."
          />
        </FormField>

        <FormField
          label="Factory"
          id="agent-factory"
          error={
            status.factories === 'error' ? `Factories did not load. ${errors.factories}` : undefined
          }
          hint="The team it works in. A trigger starts agents of one factory."
        >
          <FactorySelect
            id="agent-factory"
            factories={factories}
            value={fields.factoryId}
            disabled={status.factories !== 'success'}
            allows={(f) => takesAgents(f)}
            general={mayGeneral}
            onChange={(id) => setField('factoryId', id)}
          />
        </FormField>

        <Separator />

        {/* ── Identity model ─────────────────────────────────────────────────── */}
        <Stack gap="cozy">
          {/* Side by side they squeeze each other on a phone. */}
          <Stack direction={{ base: 'vertical', sm: 'horizontal' }} justify="between" gap="tight">
            <Text as="span" size="caption" weight="heavy" color="muted">
              Identity model
            </Text>
            <Text as="span" size="micro" color="subtle">
              Permanent: cannot be changed after creation.
            </Text>
          </Stack>
          <IdentityModeCards
            value={fields.identityMode}
            onChange={(v) => setField('identityMode', v)}
            disabledModes={disabledModes}
          />
        </Stack>
      </SectionHeading>
    </Stack>
  );
}

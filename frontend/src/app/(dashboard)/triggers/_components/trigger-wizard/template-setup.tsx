'use client';

/**
 * @tier 3 · triggers-scoped. What to do in the tool once its source exists: the
 * template's steps, with the address and the secret of the source in their texts.
 */

import {
  Anchor,
  CodeBlock,
  CopyField,
  List,
  ListItem,
  SectionLabel,
  Stack,
  Text,
} from '@keelgate/hades';
import type { SourceTemplate } from '@keelgate/shared/api';
import { fillTemplate } from '../../_lib/source-template';

interface TemplateSetupProps {
  template: SourceTemplate;
  address: string;
  secret: string;
}

export function TemplateSetup({ template, address, secret }: TemplateSetupProps) {
  return (
    <Stack gap="comfortable">
      <Stack gap="tight">
        <SectionLabel>Now connect {template.name}</SectionLabel>
        <Text size="caption" color="subtle">
          The secret is shown here once. The steps follow{' '}
          <Anchor href={template.docs} size="inherit" target="_blank" rel="noopener noreferrer">
            the documentation of {template.name}
          </Anchor>{' '}
          as it was on {template.checked}
          {template.tried === undefined
            ? ', and were not tried on a live account yet.'
            : `, and were tried on a live account on ${template.tried}.`}
        </Text>
      </Stack>
      <List ordered gap="comfortable">
        {template.steps.map((step, i) => (
          <ListItem key={step.text}>
            <Stack direction="horizontal" align="start" gap="cozy">
              <Text as="span" size="supporting" color="subtle" mono tabular>
                {i + 1}
              </Text>
              <Stack gap="snug" grow minWidth="none">
                <Text size="supporting">{step.text}</Text>
                {(step.copy ?? []).map((c) => {
                  const text = fillTemplate(c.text, address, secret).trimEnd();
                  return text.includes('\n') ? (
                    <CodeBlock key={c.label} text={text} density="compact" language="json" />
                  ) : (
                    <CopyField
                      key={c.label}
                      label={c.label}
                      value={text}
                      ariaLabel={`Copy ${c.label.toLowerCase()}`}
                      mono
                      filled
                      wrap
                      fullWidth
                    />
                  );
                })}
              </Stack>
            </Stack>
          </ListItem>
        ))}
      </List>
    </Stack>
  );
}

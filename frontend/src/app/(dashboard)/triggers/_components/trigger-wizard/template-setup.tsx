'use client';

/**
 * @tier 3 · triggers-scoped. What to do in the tool once its source exists: the
 * template's steps, with the address and the secret of the source in their texts.
 */

import { useState } from 'react';
import {
  Anchor,
  Button,
  CodeBlock,
  CopyField,
  FormField,
  Icon,
  Input,
  List,
  ListItem,
  SectionLabel,
  Stack,
  Text,
} from '@keelgate/hades';
import type { SourceTemplate, SourceTemplateCopy } from '@keelgate/shared/api';
import { fillTemplate } from '../../_lib/source-template';
import { updateSource } from '../../_services/triggers-api';

interface TemplateSetupProps {
  template: SourceTemplate;
  sourceId: string;
  address: string;
  secret: string;
}

/** Hands a text to the person as a file. */
function download(name: string, text: string) {
  const url = URL.createObjectURL(new Blob([text], { type: 'text/plain' }));
  const link = document.createElement('a');
  link.href = url;
  link.download = name;
  link.click();
  URL.revokeObjectURL(url);
}

function Paste({ copy, text }: { copy: SourceTemplateCopy; text: string }) {
  const { file, label } = copy;
  if (file !== undefined)
    return (
      <Stack direction="horizontal">
        <Button variant="secondary" onClick={() => download(file, `${text}\n`)}>
          <Icon name="arrow-down" size="xs" />
          Download {file}
        </Button>
      </Stack>
    );
  if (text.includes('\n'))
    return (
      <CodeBlock
        text={text}
        density="compact"
        {...(text.startsWith('{') && { language: 'json' as const })}
      />
    );
  return (
    <CopyField
      label={label}
      value={text}
      ariaLabel={`Copy ${label.toLowerCase()}`}
      mono
      filled
      wrap
      fullWidth
    />
  );
}

/** Takes the secret of a tool that makes its own, in the place of the one the source was created with. */
function ToolSecret({ sourceId, tool }: { sourceId: string; tool: string }) {
  const [secret, setSecret] = useState('');
  const [state, setState] = useState<'open' | 'saving' | 'saved'>('open');
  const [error, setError] = useState<string>();
  const save = async () => {
    setState('saving');
    setError(undefined);
    const result = await updateSource(sourceId, {
      rotate_secret: true,
      signing_secret: secret.trim(),
    });
    setState(result.error === null ? 'saved' : 'open');
    if (result.error === null) setSecret('');
    else setError(result.error);
  };
  if (state === 'saved')
    return (
      <Stack direction="horizontal" align="center" gap="snug">
        <Icon name="check" size="xs" color="accent" />
        <Text size="caption">Saved. Deliveries of {tool} are checked with it.</Text>
      </Stack>
    );
  return (
    <FormField label={`Secret of ${tool}`} id="template-tool-secret" error={error}>
      <Stack direction="horizontal" align="center" gap="snug">
        <Input
          id="template-tool-secret"
          type="password"
          autoComplete="off"
          value={secret}
          onChange={(e) => setSecret(e.target.value)}
        />
        <Button
          variant="secondary"
          disabled={secret.trim() === '' || state === 'saving'}
          onClick={() => void save()}
        >
          {state === 'saving' ? 'Saving' : 'Save'}
        </Button>
      </Stack>
    </FormField>
  );
}

/** How far the steps can be trusted. */
function triedNote({ tried, tried_with: version }: SourceTemplate): string {
  if (tried === undefined) return 'They were not tried on a live account yet.';
  return `They were tried with ${version ?? 'a live account'} on ${tried}.`;
}

export function TemplateSetup({ template, sourceId, address, secret }: TemplateSetupProps) {
  const makesSecret = template.steps.some((s) => s.takes_secret);
  return (
    <Stack gap="comfortable">
      <Stack gap="tight">
        <SectionLabel>Now connect {template.name}</SectionLabel>
        <Text size="caption" color="subtle">
          {!makesSecret && 'The secret is shown here once. '}The steps follow{' '}
          <Anchor href={template.docs} size="inherit" target="_blank" rel="noopener noreferrer">
            the documentation
          </Anchor>{' '}
          as it was on {template.checked}. {triedNote(template)}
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
                {(step.copy ?? []).map((c) => (
                  <Paste
                    key={c.label}
                    copy={c}
                    text={fillTemplate(c.text, address, secret).trimEnd()}
                  />
                ))}
                {step.takes_secret && <ToolSecret sourceId={sourceId} tool={template.name} />}
              </Stack>
            </Stack>
          </ListItem>
        ))}
      </List>
      {template.mcp_docs !== undefined && (
        <Text size="caption" color="subtle">
          An agent that has to read more than the delivery says, or to answer in {template.name},
          can use{' '}
          <Anchor href={template.mcp_docs} size="inherit" target="_blank" rel="noopener noreferrer">
            its MCP server
          </Anchor>
          .
        </Text>
      )}
    </Stack>
  );
}

'use client';

/**
 * @tier 3 — environments-scoped. How a new environment starts: blank, from a template or as a copy
 * of another.
 */

import {
  Button,
  Grid,
  Icon,
  RadioGroup,
  RadioGroupItem,
  SectionLabel,
  Stack,
  Text,
} from '@keelgate/hades';
import { OptionRow, SoftwareChips } from '@keelgate/components';
import { sizeLabel } from '@keelgate/lib/environments';
import type { SoftwareCatalog, SoftwareTemplate } from '@keelgate/shared/api';
import type { EnvironmentRow } from '../_types';
import { entryOf, listWords } from '../_lib/software-rules';

/** `blank`, `copy` or `template:<name>`. */
export type StartChoice = string;

export const templateChoice = (name: string): StartChoice => `template:${name}`;

/** The entries of a template that an environment may not name. */
export const leftOut = (template: SoftwareTemplate, catalog: SoftwareCatalog) =>
  template.software
    .map((s) => entryOf(catalog, s.name))
    .filter((e) => e !== undefined && !e.enabled)
    .map((e) => e!.label);

export function StartStep({
  choice,
  onChoose,
  environments,
  copyFrom,
  onCopy,
  catalog,
  onSkip,
}: {
  choice: StartChoice;
  onChoose: (choice: StartChoice) => void;
  environments: EnvironmentRow[];
  copyFrom: string;
  onCopy: (id: string) => void;
  catalog: SoftwareCatalog | null;
  /** Goes to Review, once the choice has filled the other steps. */
  onSkip: (() => void) | undefined;
}) {
  const templates = catalog?.templates ?? [];
  const option = (value: StartChoice, title: string, detail: React.ReactNode) => (
    <OptionRow
      key={value}
      control={<RadioGroupItem value={value} aria-label={title} />}
      title={title}
      detail={detail}
      selected={choice === value}
      onSelect={() => onChoose(value)}
    />
  );
  const template = templates.find((t) => templateChoice(t.name) === choice);
  const missing = template && catalog ? leftOut(template, catalog) : [];

  return (
    <Stack gap="comfortable">
      <RadioGroup value={choice} onValueChange={onChoose} aria-label="Start from">
        <Stack gap="comfortable">
          {templates.length > 0 && (
            <Stack gap="snug">
              <SectionLabel>Templates</SectionLabel>
              <Grid cols={{ base: 1, sm: 2 }} gap="snug">
                {templates.map((t) =>
                  option(
                    templateChoice(t.name),
                    t.label,
                    <Stack gap="snug">
                      <Text as="span" size="caption" color="muted">
                        {t.description}
                      </Text>
                      <SoftwareChips software={t.software} catalog={catalog} />
                    </Stack>,
                  ),
                )}
              </Grid>
            </Stack>
          )}
          <Grid cols={{ base: 1, sm: 2 }} gap="snug">
            {option('blank', 'Start blank', 'Choose an image and set up the rest yourself.')}
            {option('copy', 'Copy an environment', 'Start with everything another one has.')}
          </Grid>
        </Stack>
      </RadioGroup>

      {missing.length > 0 && (
        <Stack direction="horizontal" align="start" gap="tight" role="status">
          <Icon name="alert-circle" size="2xs" color="subtle" label="" />
          <Text as="span" size="caption" color="muted">
            Left out because it is not available here: {listWords(missing)}.
          </Text>
        </Stack>
      )}

      {choice === 'copy' &&
        (environments.length === 0 ? (
          <Text size="caption" color="muted">
            There are no environments to copy yet.
          </Text>
        ) : (
          <Stack gap="snug">
            <SectionLabel>Environment to copy</SectionLabel>
            <RadioGroup value={copyFrom} onValueChange={onCopy} aria-label="Environment to copy">
              <Stack gap="snug">
                {environments.map((env) => (
                  <OptionRow
                    key={env.id}
                    control={<RadioGroupItem value={env.id} aria-label={env.name} />}
                    title={env.name}
                    detail={[env.sandboxImage, sizeLabel(env.size)].filter(Boolean).join(', ')}
                    selected={copyFrom === env.id}
                    onSelect={() => onCopy(env.id)}
                  />
                ))}
              </Stack>
            </RadioGroup>
          </Stack>
        ))}

      {onSkip && (
        <Stack direction="horizontal">
          <Button variant="outline" size="sm" onClick={onSkip}>
            Go straight to Review
          </Button>
        </Stack>
      )}
    </Stack>
  );
}

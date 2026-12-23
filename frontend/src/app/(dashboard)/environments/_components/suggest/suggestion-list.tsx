'use client';

/** @tier 3 — environments-scoped. What the files ask for, each part with a tick and its reason. */

import { Callout, Checkbox, SectionLabel, Stack, Text } from '@keelgate/hades';
import type { EnvironmentSuggestion, SuggestionChoice } from '@keelgate/shared/api';

const WRAP = { overflowWrap: 'anywhere' } as const;
const SIZE_LABEL: Record<string, string> = {
  small: 'Small',
  medium: 'Medium',
  large: 'Large',
  'x-large': 'X-Large',
};

export const IMAGE_KEY = 'image';
export const SIZE_KEY = 'size';
export const softwareKey = (name: string) => `software:${name}`;

const why = ({ reason, file }: SuggestionChoice) =>
  file ? `${reason} From ${file}.` : `${reason}`;

function Tick({
  id,
  title,
  choice,
  ticked,
  onTick,
}: {
  id: string;
  title: string;
  choice: SuggestionChoice;
  ticked: ReadonlySet<string>;
  onTick: (id: string, on: boolean) => void;
}) {
  return (
    <Checkbox checked={ticked.has(id)} onChange={(on) => onTick(id, on)}>
      <Stack gap="none" minWidth="none">
        <Text size="supporting" weight="emphasis" style={WRAP}>
          {title}
        </Text>
        <Text size="caption" color="muted" style={WRAP}>
          {why(choice)}
        </Text>
      </Stack>
    </Checkbox>
  );
}

export function SuggestionList({
  suggestion,
  ticked,
  onTick,
}: {
  suggestion: EnvironmentSuggestion;
  ticked: ReadonlySet<string>;
  onTick: (id: string, on: boolean) => void;
}) {
  const { sandbox_image, software, size, template, missing, hints, files } = suggestion;
  const tick = { ticked, onTick };
  return (
    <Stack gap="comfortable">
      <Stack gap="cozy">
        <SectionLabel>Suggested</SectionLabel>
        {template && (
          <Text size="caption" color="muted">
            This looks like the {template.label} template.
          </Text>
        )}
        {sandbox_image && (
          <Tick
            id={IMAGE_KEY}
            title={`Image ${sandbox_image.name}`}
            choice={sandbox_image}
            {...tick}
          />
        )}
        {software.map((choice) => (
          <Tick
            key={choice.name}
            id={softwareKey(choice.name)}
            title={
              choice.name.startsWith('custom/')
                ? (choice.label ?? choice.name)
                : `${choice.label ?? choice.name} ${choice.version ?? ''}`
            }
            choice={choice}
            {...tick}
          />
        ))}
        {size && (
          <Tick
            id={SIZE_KEY}
            title={`Size ${SIZE_LABEL[size.name] ?? size.name}`}
            choice={size}
            {...tick}
          />
        )}
      </Stack>
      {missing.length > 0 && (
        <Callout variant="warning">
          <Stack gap="snug">
            <Text size="supporting" weight="emphasis">
              Not in the catalogue
            </Text>
            {missing.map((note) => (
              <Text key={`${note.name}`} size="caption" style={WRAP}>
                {note.name}: {note.text} {note.file && `From ${note.file}.`}
              </Text>
            ))}
          </Stack>
        </Callout>
      )}
      {hints.length > 0 && (
        <Stack gap="snug">
          <SectionLabel>Worth knowing</SectionLabel>
          {hints.map((note) => (
            <Text key={`${note.file}:${note.text}`} size="caption" color="muted" style={WRAP}>
              {note.text} {note.file && `From ${note.file}.`}
            </Text>
          ))}
        </Stack>
      )}
      <Text size="caption" color="subtle" style={WRAP}>
        {files.length ? `Files read: ${files.join(', ')}.` : 'No file was read.'}
      </Text>
    </Stack>
  );
}

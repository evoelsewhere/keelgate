'use client';

import { useState } from 'react';
import type { Meta, StoryObj } from '@storybook/react';
import { Stack, TemplateField } from '@keelgate/hades';
import { FilterRowsEditor } from './filter-rows-editor';
import type { FilterRow } from './filter-rows-editor';
import type { SchemaCatalogEntry } from './trigger-wizard/field-catalog';

/** The sentence-style filter rows, in the states of the event filters redesign. */
const meta: Meta<typeof FilterRowsEditor> = {
  title: 'Pages/Triggers/Filter rows',
  component: FilterRowsEditor,
  parameters: { layout: 'padded' },
};

export default meta;
type Story = StoryObj<typeof FilterRowsEditor>;

const FIELDS: SchemaCatalogEntry[] = [
  { token: 'action', description: 'What happened to the pull request', group: 'event' },
  { token: 'pull_request.draft', description: 'Whether it is a draft', group: 'pull_request' },
  { token: 'pull_request.base.ref', description: 'Target branch', group: 'pull_request' },
  { token: 'pull_request.head.ref', description: 'Source branch', group: 'pull_request' },
  { token: 'sender.login', description: 'Who triggered the event', group: 'sender' },
];

function Editable({ initial, showIncomplete }: { initial: FilterRow[]; showIncomplete?: boolean }) {
  const [rows, setRows] = useState(initial);
  return (
    <Stack gap="snug" maxWidth="prose">
      <FilterRowsEditor
        rows={rows}
        fields={FIELDS}
        onChange={setRows}
        showIncomplete={showIncomplete ?? false}
      />
    </Stack>
  );
}

export const Default: Story = {
  render: () => (
    <Editable
      initial={[
        { field: 'action', values: 'opened | reopened | ready_for_review' },
        { field: 'pull_request.base.ref', values: 'main' },
      ]}
    />
  ),
};

/** A row that has just been added, before a field is chosen. */
export const NewFilterEmpty: Story = {
  render: () => (
    <Editable
      initial={[
        { field: 'action', values: 'opened' },
        { field: '', values: '' },
      ]}
    />
  ),
};

const LABELS: SchemaCatalogEntry[] = [
  { token: 'detail-type', description: 'What happened', group: 'event' },
  { token: 'detail.project-name', description: 'The project', group: 'detail' },
  { token: 'data."incident.status"', description: 'Where the incident stands', group: 'data' },
  { token: 'commonLabels.<name>', description: 'A label', group: 'commonLabels', pattern: true },
];

function QuotedNames() {
  const [rows, setRows] = useState<FilterRow[]>([
    { field: 'detail-type', values: 'CodeBuild Build State Change' },
    {
      field: 'commonLabels."app.kubernetes.io/name"',
      pattern: 'commonLabels.<name>',
      patternName: 'app.kubernetes.io/name',
      values: 'checkout',
    },
  ]);
  const [prompt, setPrompt] = useState(
    'Look at {{ detail.project-name }}, now {{ data."incident.status" }}.',
  );
  return (
    <Stack gap="snug" maxWidth="prose">
      <FilterRowsEditor rows={rows} fields={LABELS} onChange={setRows} showIncomplete={false} />
      <TemplateField aria-label="Prompt" value={prompt} onChange={setPrompt} catalog={LABELS} />
    </Stack>
  );
}

/** Names with a dash, and names in quotes since they hold a dot, in a filter and in a prompt. */
export const NamesWithADashOrADot: Story = { render: () => <QuotedNames /> };

/** What Save shows for a row that names a field but no value. */
export const IncompleteOnSave: Story = {
  render: () => (
    <Editable
      showIncomplete
      initial={[
        { field: 'action', values: 'opened' },
        { field: 'sender.login', operator: 'contains', values: '' },
      ]}
    />
  ),
};

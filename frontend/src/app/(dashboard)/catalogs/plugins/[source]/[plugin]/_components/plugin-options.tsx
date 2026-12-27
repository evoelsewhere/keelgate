'use client';

/**
 * @tier 3 — catalogs/plugins-scoped. The settings a plugin declares. A secret one has no field: it
 * is entered where the credential is kept.
 */

import { useState } from 'react';
import {
  Alert,
  Button,
  Card,
  Checkbox,
  Form,
  FormField,
  Input,
  NativeSelect,
  Stack,
  Text,
  Textarea,
  Toggle,
} from '@keelgate/hades';
import type { PluginDetail, PluginDetailOption, PluginOptionValue } from '@keelgate/shared/api';
import { putPluginOptions } from '../../../../_services/plugins-api';
import { WRAP } from './parts';
import { kindName } from './plugin-words';

type Draft = Record<string, string | boolean | string[]>;

function draftOf(option: PluginDetailOption): string | boolean | string[] {
  const value = option.set ? option.value : undefined;
  if (option.type === 'boolean')
    return value === undefined ? option.default === 'true' : value === true;
  if (option.multiple) {
    const list = Array.isArray(value) ? value.map(String) : [];
    return option.choices?.length ? list : list.join('\n');
  }
  return value === undefined ? '' : String(value);
}

/** A yes or no option that has no value at all is drawn as off, and off can still be saved. */
const undecided = (option: PluginDetailOption) =>
  option.type === 'boolean' && !option.set && !option.default;

/** What a field's text means; null clears the value. */
function valueOf(option: PluginDetailOption, draft: Draft[string]): PluginOptionValue | null {
  if (typeof draft === 'boolean') return draft;
  // A number that cannot be read is sent as it is: the API says what is wrong with it.
  const item = (text: string) =>
    option.type === 'number' && Number.isFinite(Number(text)) ? Number(text) : text;
  if (Array.isArray(draft)) return draft.length ? draft.map(item) : null;
  if (draft.trim() === '') return null;
  if (!option.multiple) return item(draft);
  return draft
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean)
    .map(item);
}

/** The names of the parts that use an option, as "MCP server zendesk". */
function users(option: PluginDetailOption, plugin: PluginDetail) {
  return option.usedBy.map((id) => {
    const part = plugin.components.find((c) => c.id === id);
    return part ? { part, name: `${kindName(part.kind)} ${part.name}` } : { name: id };
  });
}

function range({ min, max }: PluginDetailOption) {
  if (min != null && max != null) return `From ${min} to ${max}.`;
  if (min != null) return `At least ${min}.`;
  return max != null ? `At most ${max}.` : '';
}

function hintOf(option: PluginDetailOption) {
  const fallback =
    option.default === undefined || option.type === 'boolean'
      ? ''
      : `Empty uses ${option.default}.`;
  const lines = option.multiple && !option.choices?.length ? 'One value per line.' : '';
  return (
    [option.description, lines, range(option), fallback].filter(Boolean).join(' ') || undefined
  );
}

const empty = (option: PluginDetailOption) => !option.set && option.default === undefined;

function Waiting({ option, plugin }: { option: PluginDetailOption; plugin: PluginDetail }) {
  const waiting = users(option, plugin).filter((user) => user.part?.blocked);
  if (!waiting.length || !(option.sensitive || empty(option))) return null;
  return (
    <Text size="caption" color="muted">
      Waiting for it: {waiting.map((user) => user.name).join(', ')}.
    </Text>
  );
}

/** Where a secret goes, by what uses it. */
function secretNote(option: PluginDetailOption, plugin: PluginDetail) {
  const servers = users(option, plugin).filter(
    (user) => user.part?.server && user.part.server.transport !== 'stdio',
  );
  const entered = servers.length
    ? `A secret. You enter it when you connect the server ${servers
        .map((user) => user.part!.name)
        .join(', ')}; it is never saved with the plugin.`
    : 'A secret. It is never saved with the plugin, and a part that needs it in the sandbox stays off.';
  return entered;
}

function Field({
  option,
  draft,
  error,
  onChange,
}: {
  option: PluginDetailOption;
  draft: Draft[string];
  error: string | undefined;
  onChange: (value: Draft[string]) => void;
}) {
  const label = option.required ? `${option.title} (required)` : option.title;
  const hint = hintOf(option);
  const isPath = option.type === 'directory' || option.type === 'file';
  const messages = { ...(hint && { hint }), ...(error && { error }) };
  if (option.type === 'boolean') {
    return (
      <Stack gap="tight">
        <Stack direction="horizontal" align="center" gap="cozy" justify="between">
          <Text size="supporting" weight="emphasis">
            {label}
          </Text>
          <Toggle aria-label={label} checked={draft === true} onChange={onChange} />
        </Stack>
        {option.description && (
          <Text size="caption" color="muted">
            {option.description}
          </Text>
        )}
        {error && <Alert variant="error">{error}</Alert>}
      </Stack>
    );
  }
  if (option.choices?.length && option.multiple) {
    const chosen = Array.isArray(draft) ? draft : [];
    return (
      <Stack gap="tight" role="group" aria-label={label}>
        <Text size="supporting" weight="emphasis">
          {label}
        </Text>
        {option.choices.map((choice) => (
          <Checkbox
            key={choice}
            checked={chosen.includes(choice)}
            onChange={(on) =>
              onChange(on ? [...chosen, choice] : chosen.filter((c) => c !== choice))
            }
          >
            {choice}
          </Checkbox>
        ))}
        {hint && (
          <Text size="caption" color="muted">
            {hint}
          </Text>
        )}
        {error && <Alert variant="error">{error}</Alert>}
      </Stack>
    );
  }
  return (
    <FormField label={label} {...messages}>
      {option.choices?.length ? (
        <NativeSelect value={String(draft)} onChange={(e) => onChange(e.target.value)}>
          <option value="">Not set</option>
          {option.choices.map((choice) => (
            <option key={choice} value={choice}>
              {choice}
            </option>
          ))}
        </NativeSelect>
      ) : option.multiple ? (
        <Textarea
          value={String(draft)}
          mono={isPath}
          autoResize
          spellCheck={false}
          onChange={(e) => onChange(e.target.value)}
        />
      ) : (
        <Input
          value={String(draft)}
          mono={isPath}
          inputMode={option.type === 'number' ? 'decimal' : undefined}
          spellCheck={false}
          onChange={(e) => onChange(e.target.value)}
        />
      )}
    </FormField>
  );
}

interface Props {
  plugin: PluginDetail;
  canWrite: boolean;
  onSaved: (plugin: PluginDetail) => void;
}

export function PluginOptions({ plugin, canWrite, onSaved }: Props) {
  const options = plugin.options ?? [];
  const [draft, setDraft] = useState<Draft>({});
  const [fields, setFields] = useState<Record<string, string>>({});
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [saved, setSaved] = useState(false);
  const changed = options.filter(
    (o) =>
      o.key in draft &&
      (undecided(o) || JSON.stringify(draft[o.key]) !== JSON.stringify(draftOf(o))),
  );

  async function save() {
    setBusy(true);
    setError(undefined);
    setFields({});
    const values = Object.fromEntries(changed.map((o) => [o.key, valueOf(o, draft[o.key]!)]));
    const res = await putPluginOptions(plugin.source, plugin.name, { values });
    setBusy(false);
    if (res.error) {
      setFields(res.error.fields ?? {});
      setError(res.error.fields ? undefined : res.error.message);
      return;
    }
    setDraft({});
    setSaved(true);
    onSaved(res.data);
  }

  return (
    <Card>
      <Form
        aria-label="Plugin options"
        gap="none"
        noValidate
        onSubmit={(event) => {
          event.preventDefault();
          if (changed.length && !busy) void save();
        }}
      >
        {options.map((option, i) => (
          <Stack
            key={option.key}
            gap="tight"
            paddingInline="comfortable"
            paddingBlock="cozy"
            align="stretch"
            {...(i > 0 && { style: { boxShadow: '0 -1px 0 var(--color-border-subtle)' } })}
          >
            <Stack maxWidth="document" gap="tight" align="stretch">
              {option.sensitive || !canWrite ? (
                <Stack gap="tight">
                  <Text size="supporting" weight="emphasis">
                    {option.title}
                    {option.required ? ' (required)' : ''}
                  </Text>
                  {option.sensitive ? (
                    <Text size="supporting" color="muted">
                      {secretNote(option, plugin)}
                    </Text>
                  ) : (
                    <Text size="supporting" style={WRAP}>
                      {option.set
                        ? [option.value].flat().join(', ')
                        : option.default === undefined
                          ? 'Not set'
                          : `Not set, ${option.default} is used`}
                    </Text>
                  )}
                </Stack>
              ) : (
                <Field
                  option={option}
                  draft={draft[option.key] ?? draftOf(option)}
                  error={fields[option.key]}
                  onChange={(value) => {
                    setSaved(false);
                    setDraft((prev) => ({ ...prev, [option.key]: value }));
                  }}
                />
              )}
              <Waiting option={option} plugin={plugin} />
            </Stack>
          </Stack>
        ))}
        {options.some((o) => !o.sensitive) && (
          <Stack
            gap="snug"
            paddingInline="comfortable"
            paddingBlock="cozy"
            style={{ boxShadow: '0 -1px 0 var(--color-border-subtle)' }}
          >
            {error && <Alert variant="error">{error}</Alert>}
            {canWrite ? (
              <Stack direction="horizontal" align="center" gap="cozy">
                <Button
                  type="submit"
                  variant="secondary"
                  size="sm"
                  disabled={busy || changed.length === 0}
                >
                  {busy ? 'Saving…' : 'Save options'}
                </Button>
                <Text size="caption" color="subtle" aria-live="polite">
                  {saved ? 'Saved' : ''}
                </Text>
              </Stack>
            ) : (
              <Text size="caption" color="subtle">
                Changing these needs the skills:write permission.
              </Text>
            )}
          </Stack>
        )}
      </Form>
    </Card>
  );
}

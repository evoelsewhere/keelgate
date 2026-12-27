'use client';

/**
 * @tier 3 — environments-scoped. The hosts of an environment: a field that adds one, the hosts as
 * rows that can be removed, and the common package registries in one press.
 */

import { Button, Icon, Input, Stack, Text } from '@keelgate/hades';
import { COMMON_PACKAGE_REGISTRIES } from '../_types';

interface EgressHostsEditorProps {
  value: string[];
  onChange: (hosts: string[]) => void;
  /** What the field holds and has not been added. The form keeps it, so that none is lost. */
  draft: string;
  onDraftChange: (draft: string) => void;
}

export function EgressHostsEditor({
  value,
  onChange,
  draft,
  onDraftChange: setDraft,
}: EgressHostsEditorProps) {
  const add = () => {
    const host = draft.trim();
    if (!host) return;
    if (!value.includes(host)) onChange([...value, host]);
    setDraft('');
  };

  const addCommonRegistries = () =>
    onChange([...value, ...COMMON_PACKAGE_REGISTRIES.filter((host) => !value.includes(host))]);

  return (
    <Stack gap="snug">
      <Stack gap="tight">
        <Stack direction="horizontal" gap="snug" align="center">
          <Stack grow minWidth="none">
            <Input
              aria-label="Add a host"
              mono
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  e.preventDefault();
                  add();
                }
              }}
              placeholder="api.github.com"
            />
          </Stack>
          <Button type="button" variant="outline" onClick={add}>
            Add
          </Button>
        </Stack>
        <Text size="caption" color="muted">
          A name (api.github.com), every subdomain (*.github.com), or * for any host.
        </Text>
      </Stack>

      {value.length > 0 && (
        <Stack gap="none" role="list" aria-label="Allowed hosts">
          {value.map((host) => (
            <Stack
              key={host}
              role="listitem"
              direction="horizontal"
              align="center"
              justify="between"
              gap="snug"
              style={{ minHeight: 40, borderBottom: '1px solid var(--color-border-subtle)' }}
            >
              <Text size="supporting" mono style={{ overflowWrap: 'anywhere' }}>
                {host}
              </Text>
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                onClick={() => onChange(value.filter((h) => h !== host))}
                aria-label={`Remove ${host}`}
              >
                <Icon name="trash" size="2xs" color="subtle" label="" />
              </Button>
            </Stack>
          ))}
        </Stack>
      )}

      <Stack align="start">
        <Button type="button" variant="ghost" size="sm" onClick={addCommonRegistries}>
          <Icon name="plus" size="2xs" label="" />
          Add common package registries
        </Button>
      </Stack>
    </Stack>
  );
}

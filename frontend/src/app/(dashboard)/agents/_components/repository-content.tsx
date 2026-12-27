'use client';

/**
 * @tier 3 — agents-scoped. "Use what the repository brings": one agent's choice in the Configure dialog
 * and the builder, and the organization's default behind it.
 */

import { useState } from 'react';
import {
  Alert,
  Button,
  Icon,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  SegmentedControl,
  Stack,
  Text,
  ToggleRow,
} from '@keelgate/hades';
import { TimeAgo } from '@keelgate/components';
import type { AgentFramework } from '@keelgate/shared/api';
import { useHasScope, useTenantLocked } from '../../_components/permissions-provider';
import { useAgentDefaults } from '../_hooks/use-agent-defaults';

export const REPOSITORY_SETTING = 'Use what the repository brings';

const WHAT =
  "The skills, commands, agents and rules of the repositories a run works on are given to the agent, under the repository's name. Their hooks, servers and settings never run or apply.";

/** What off leaves: Claude Code finds some of a checkout by itself. */
function offLine(framework: AgentFramework): string {
  const own =
    framework === 'claude-code'
      ? ' Claude Code still finds the skills and CLAUDE.md of a checkout when it opens files there.'
      : '';
  return `Nothing is read before a run, and nothing is announced after a clone.${own}`;
}

export function RepositoryContentSetting({
  value,
  framework,
  readOnly = false,
  onChange,
}: {
  /** Null takes the organization's default. */
  value: boolean | null;
  framework: AgentFramework;
  readOnly?: boolean;
  onChange: (value: boolean | null) => void;
}) {
  const { defaults } = useAgentDefaults();
  const fallback = defaults ? (defaults.repository_content ? 'on' : 'off') : undefined;
  const on = value ?? defaults?.repository_content;
  const inherited = `Organization default${fallback ? ` (${fallback})` : ''}`;
  return (
    <Stack gap="snug" align="start" role="group" aria-label={REPOSITORY_SETTING}>
      <Stack gap="tight">
        <Text size="supporting" weight="emphasis">
          {REPOSITORY_SETTING}
        </Text>
        <Text size="caption" color="muted">
          {WHAT}
        </Text>
      </Stack>
      {readOnly ? (
        <Text size="supporting">{value === null ? inherited : value ? 'On' : 'Off'}</Text>
      ) : (
        <SegmentedControl
          aria-label={REPOSITORY_SETTING}
          value={value === null ? 'default' : value ? 'on' : 'off'}
          onChange={(v) => onChange(v === 'default' ? null : v === 'on')}
          options={[
            { value: 'default', label: inherited },
            { value: 'on', label: 'On' },
            { value: 'off', label: 'Off' },
          ]}
        />
      )}
      {on === false && (
        <Text size="caption" color="muted">
          {offLine(framework)}
        </Text>
      )}
    </Stack>
  );
}

function DefaultsDialog({ onClose }: { onClose: () => void }) {
  const { defaults, error, reload, save } = useAgentDefaults();
  const hasScope = useHasScope('agents:types:write');
  const locked = useTenantLocked();
  const canWrite = hasScope && !locked;
  const [draft, setDraft] = useState<boolean | null>(null);
  const [saving, setSaving] = useState(false);
  const on = draft ?? defaults?.repository_content ?? true;
  const changed = !!defaults && draft !== null && draft !== defaults.repository_content;

  async function submit() {
    setSaving(true);
    const saved = await save({ repository_content: on });
    setSaving(false);
    if (saved) onClose();
  }

  return (
    <Modal open onClose={onClose}>
      <ModalHeader
        title="Defaults for agents"
        description="What an agent uses when it has no choice of its own."
      />
      <ModalBody>
        <Stack gap="cozy">
          {error && (
            <Alert variant="error">
              <Stack gap="snug" align="start">
                <Text size="supporting">{error.message}</Text>
                {!defaults && (
                  <Button variant="outline" size="sm" onClick={reload}>
                    Try again
                  </Button>
                )}
              </Stack>
            </Alert>
          )}
          {!defaults ? (
            !error && (
              <Text size="supporting" color="muted" role="status">
                Loading the defaults…
              </Text>
            )
          ) : canWrite ? (
            <ToggleRow
              label={REPOSITORY_SETTING}
              description={WHAT}
              checked={on}
              onChange={setDraft}
            />
          ) : (
            <Stack gap="tight">
              <Text size="supporting" weight="emphasis">
                {REPOSITORY_SETTING}: {on ? 'on' : 'off'}
              </Text>
              <Text size="caption" color="muted">
                {WHAT}
              </Text>
              <Text size="caption" color="subtle">
                {locked
                  ? "This organization's settings are managed in git."
                  : 'Changing it needs the agents:types:write permission.'}
              </Text>
            </Stack>
          )}
          {defaults?.updated_at && (
            <Text size="caption" color="subtle">
              Changed by {defaults.updated_by_name || defaults.updated_by}{' '}
              <TimeAgo at={defaults.updated_at} />
            </Text>
          )}
        </Stack>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size="sm" onClick={onClose}>
          {canWrite ? 'Cancel' : 'Close'}
        </Button>
        {canWrite && (
          <Button size="sm" disabled={!changed || saving} onClick={() => void submit()}>
            {saving ? 'Saving…' : 'Save'}
          </Button>
        )}
      </ModalFooter>
    </Modal>
  );
}

/** The agents page's way into the organization's defaults. */
/** `narrow` leaves the word out, where the buttons of the header share the width of a phone. */
export function AgentDefaultsButton({ narrow = false }: { narrow?: boolean }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button
        variant="ghost"
        {...(narrow && { size: 'icon', 'aria-label': 'Defaults' })}
        onClick={() => setOpen(true)}
      >
        <Icon name="sliders-horizontal" size="xs" label="" />
        {!narrow && 'Defaults'}
      </Button>
      {open && <DefaultsDialog onClose={() => setOpen(false)} />}
    </>
  );
}

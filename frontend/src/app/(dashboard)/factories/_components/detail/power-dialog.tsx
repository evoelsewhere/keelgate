'use client';

/**
 * @tier 3: factories-scoped. Turns the triggers of a factory off, or on again. A sync never turns one on and leaves one
 * that is off alone, so this holds. Which of them were on before is not recorded, so a person chooses what to turn on.
 */

import { useState, type ReactNode } from 'react';
import {
  Alert,
  Button,
  Checkbox,
  Modal,
  ModalBody,
  ModalColumns,
  ModalFooter,
  ModalHeader,
  Stack,
  Text,
} from '@keelgate/hades';
import { plural } from '@keelgate/utils';
import { updateTrigger } from '../../../triggers/_services/triggers-api';
import type { TriggerRow } from '../../../triggers/_types';
import { triggerWords } from '../../_lib/trigger-words';

export interface PowerDialogProps {
  name: string;
  /** What to do: turn off those that are on, or choose among those that are off. */
  to: 'off' | 'on';
  /** The triggers of the factory. */
  triggers: TriggerRow[];
  /** A trigger that the repository brings later starts turned on. */
  newStartOn: boolean;
  onClose: () => void;
  /** Some of them changed. */
  onChanged: () => void;
}

export function PowerDialog({
  name,
  to,
  triggers,
  newStartOn,
  onClose,
  onChanged,
}: PowerDialogProps) {
  const on = to === 'on';
  // A trigger without its source cannot be turned on.
  const [listed, setListed] = useState(() =>
    triggers.filter((t) => t.enabled !== on && (!on || !t.sourceMissing)),
  );
  // Those that fired before are the likely ones.
  const [chosen, setChosen] = useState(
    () => new Set(listed.filter((t) => !on || t.stats.lastFiredAt !== null).map((t) => t.id)),
  );
  const [busy, setBusy] = useState(false);
  const [problems, setProblems] = useState<string[]>([]);

  async function apply() {
    setBusy(true);
    setProblems([]);
    const ids = listed.filter((t) => chosen.has(t.id));
    const results = await Promise.all(
      ids.map(async (t) => ({ t, error: (await updateTrigger(t.id, { enabled: on })).error })),
    );
    setBusy(false);
    const failed = results.filter((r) => r.error !== null);
    if (failed.length < results.length) onChanged();
    if (failed.length === 0) return onClose();
    setListed(failed.map((r) => r.t));
    setProblems(failed.map((r) => `${r.t.name}: ${r.error}`));
  }

  const long = listed.length > 6;
  return (
    <Modal open onClose={onClose} size={long ? 'wide' : 'md'}>
      <ModalHeader
        title={on ? `Turn on ${name}` : `Pause ${name}`}
        description={
          on
            ? 'Choose the triggers that start work again. It is not recorded which of them were on before the pause.'
            : 'Its triggers are turned off, so nothing new starts by itself. Runs at work go on, and a sync turns none of these on again.'
        }
      />
      <ModalBody>
        <Stack gap="cozy">
          <Columns when={long}>
            {listed.map((t) => {
              const words = triggerWords(t);
              const text = `${words.text}${words.value ? ` ${words.value}` : ''}`;
              const known = t.stats.lastFiredAt === null ? `${text}. Never fired` : text;
              return on ? (
                <Checkbox
                  key={t.id}
                  checked={chosen.has(t.id)}
                  disabled={busy}
                  onChange={(checked) =>
                    setChosen((now) => {
                      const next = new Set(now);
                      if (checked) next.add(t.id);
                      else next.delete(t.id);
                      return next;
                    })
                  }
                >
                  <Named name={t.name} detail={known} />
                </Checkbox>
              ) : (
                <Named key={t.id} name={t.name} detail={text} />
              );
            })}
          </Columns>
          {!on && newStartOn && (
            <Alert variant="info">
              A new trigger that the repository brings starts turned on, also during the pause.
            </Alert>
          )}
          {problems.length > 0 && (
            <Alert variant="error">
              <Stack gap="tight">
                {problems.map((p) => (
                  <Text key={p} size="supporting">
                    {p}
                  </Text>
                ))}
              </Stack>
            </Alert>
          )}
        </Stack>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size="sm" onClick={onClose}>
          Cancel
        </Button>
        <Button size="sm" disabled={busy || chosen.size === 0} onClick={() => void apply()}>
          {busy
            ? on
              ? 'Turning on…'
              : 'Pausing…'
            : on
              ? `Turn on ${plural(chosen.size, 'trigger', 'triggers')}`
              : `Turn off ${plural(listed.length, 'trigger', 'triggers')}`}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

/** A long list stands in two columns, so the dialog does not run down the window. */
function Columns({ when, children }: { when: boolean; children: ReactNode }) {
  return when ? <ModalColumns>{children}</ModalColumns> : children;
}

function Named({ name, detail }: { name: string; detail: string }) {
  return (
    <Stack gap="none" minWidth="none">
      <Text as="span" size="supporting" style={{ overflowWrap: 'anywhere' }}>
        {name}
      </Text>
      <Text as="span" size="caption" color="muted" style={{ overflowWrap: 'anywhere' }}>
        {detail}
      </Text>
    </Stack>
  );
}

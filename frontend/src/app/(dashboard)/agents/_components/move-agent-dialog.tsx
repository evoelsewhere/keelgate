'use client';

/**
 * @tier 3: agents-scoped. Moves an agent to another factory. Its triggers go with it, so the dialog names those that would
 * then start agents of two factories: they go on working, and no new one like them can be made.
 */

import { useEffect, useId, useMemo, useState } from 'react';
import {
  Alert,
  Button,
  Form,
  FormField,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Stack,
  Text,
} from '@keelgate/hades';
import { GENERAL_FACTORY, type AgentIdentityMode, type Factory } from '@keelgate/shared/api';
import { useHasScope, useHasScopeWithin } from '../../_components/permissions-provider';
import { FactorySelect } from '../../factories/_components/factory-select';
import { takesAgents } from '../../factories/_lib/factory-words';
import { listFactories } from '../../factories/_services/factories-api';
import { listTriggers } from '../../triggers/_services/triggers-api';
import { runTargets, toTriggerRow, type TriggerRow } from '../../triggers/_types';
import { updateAgentType } from '../[slug]/_services/agent-detail-api';

export interface MoveAgentDialogProps {
  agent: { id: string; name: string; identityMode: AgentIdentityMode };
  onClose: () => void;
  onMoved: () => void;
}

export function MoveAgentDialog({ agent, onClose, onMoved }: MoveAgentDialogProps) {
  const id = useId();
  const mayGeneral = useHasScope(`agents:types:${agent.identityMode}:write`);
  const seesTriggers = useHasScopeWithin('triggers:read');
  const [factories, setFactories] = useState<Factory[] | null>(null);
  const [triggers, setTriggers] = useState<TriggerRow[] | null>(null);
  const [chosen, setChosen] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);

  useEffect(() => {
    let open = true;
    void listFactories().then((res) => {
      if (!open) return;
      if (res.ok) setFactories(res.data.factories);
      else setProblem(`Factories did not load. ${res.message}`);
    });
    if (seesTriggers)
      void listTriggers().then((res) => {
        if (open && res.error === null) setTriggers(res.triggers.map(toTriggerRow));
      });
    return () => {
      open = false;
    };
  }, [seesTriggers]);

  const factoryOf = useMemo(
    () => new Map((factories ?? []).flatMap((f) => f.agents.map((a) => [a.id, f.id] as const))),
    [factories],
  );
  const from = factoryOf.get(agent.id) ?? GENERAL_FACTORY;
  const mine = triggers?.filter((t) => runTargets(t).includes(agent.id)) ?? [];
  const crossing =
    chosen === ''
      ? []
      : mine.filter((t) =>
          runTargets(t).some(
            (other) => other !== agent.id && (factoryOf.get(other) ?? GENERAL_FACTORY) !== chosen,
          ),
        );
  const nowhere =
    factories !== null &&
    from === GENERAL_FACTORY &&
    !factories.some((f) => !f.general && takesAgents(f, agent.identityMode));

  async function move() {
    if (busy || chosen === '') return;
    setBusy(true);
    setProblem(null);
    const { error } = await updateAgentType(agent.id, { factory_id: chosen });
    setBusy(false);
    if (error !== null) return setProblem(error);
    onMoved();
  }

  return (
    <Modal open onClose={onClose}>
      <ModalHeader
        title={`Move ${agent.name}`}
        description="The triggers that start it go with it. Whoever has access to the new factory can then see its runs, and access by the old one ends."
      />
      <ModalBody>
        <Form id={id} onSubmit={() => void move()}>
          <Stack gap="comfortable">
            {nowhere ? (
              <Text size="supporting" color="muted">
                There is no other factory that you may add agents to.
              </Text>
            ) : (
              <FormField
                label="Factory"
                id={`${id}-factory`}
                hint={`It is in ${factories?.find((f) => f.id === from)?.name ?? 'General'} now.`}
              >
                <FactorySelect
                  id={`${id}-factory`}
                  factories={factories ?? []}
                  value={chosen}
                  except={from}
                  allows={(f) => takesAgents(f, agent.identityMode)}
                  general={mayGeneral}
                  placeholder={
                    factories === null && !problem ? 'Loading factories…' : 'Choose a factory'
                  }
                  disabled={factories === null || busy}
                  onChange={setChosen}
                />
              </FormField>
            )}
            {crossing.length > 0 && (
              <Alert variant="warning">
                {crossing.length === 1
                  ? `${crossing[0]!.name} would then start agents of two factories. It goes on working and shows in both.`
                  : `${crossing.map((t) => t.name).join(', ')} would then start agents of two factories. They go on working and show in both.`}
              </Alert>
            )}
            {chosen !== '' && triggers === null && (
              <Text size="caption" color="muted">
                {seesTriggers
                  ? 'Its triggers are not known yet.'
                  : 'You may not see triggers, so it is not known here whether one would then start agents of two factories.'}
              </Text>
            )}
            {problem && <Alert variant="error">{problem}</Alert>}
          </Stack>
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size="sm" onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" form={id} size="sm" disabled={busy || chosen === ''}>
          {busy ? 'Moving…' : 'Move agent'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

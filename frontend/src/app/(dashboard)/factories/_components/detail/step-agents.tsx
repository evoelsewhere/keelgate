'use client';

/** @tier 3: factories-scoped. The agents of the chosen step, each with what it works with: model, environment, skills, access and limits. */

import { useState } from 'react';
import Link from 'next/link';
import {
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  FactList,
  Icon,
  Stack,
  Text,
  type Fact,
} from '@keelgate/hades';
import { AgentAvatar } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { AgentType } from '@keelgate/shared/api';
import { useAgentFacts } from '../../_hooks/use-agent-facts';
import { accessLines, environmentWords, limitWords, modelWords } from '../../_lib/agent-words';
import type { FlowAgent } from '../../_lib/flow-model';

function Details({ agent }: { agent: AgentType }) {
  const { budget, environments } = useAgentFacts(agent.id);
  const access = accessLines(agent);
  const limits = limitWords(budget);
  const facts: Fact[] = [
    { label: 'Model', value: modelWords(agent) },
    { label: 'Runs in', value: environmentWords(agent.environments, environments) },
    { label: 'Skills', value: agent.bundles?.length ? agent.bundles.join(', ') : 'None' },
    {
      label: 'May use',
      value:
        access.length === 0 ? (
          'Nothing outside its sandbox'
        ) : (
          <Stack gap="tight">
            {access.map((line) => (
              <Text key={line} as="span" size="supporting">
                {line}
              </Text>
            ))}
          </Stack>
        ),
    },
    { label: 'Runs at once', value: String(agent.max_concurrent_runs) },
    // Without an answer nothing is claimed: a budget may be there that could not be read.
    ...(limits ? [{ label: 'Limits', value: limits }] : []),
  ];
  return (
    <Stack gap="tight" minWidth="none" style={{ padding: '0 12px 6px 50px' }}>
      {agent.description && (
        <Text size="caption" color="muted">
          {agent.description}
        </Text>
      )}
      <FactList facts={facts} />
    </Stack>
  );
}

function StepAgent({ of: { name, label, agent }, folded }: { of: FlowAgent; folded: boolean }) {
  const [open, setOpen] = useState(!folded);
  const head = (
    <Stack
      direction="horizontal"
      align="center"
      gap="none"
      minWidth="none"
      style={{ padding: '7px 12px', columnGap: 10 }}
    >
      <AgentAvatar slug={agent?.slug ?? name} size={28} />
      <Stack grow minWidth="none">
        <Text as="span" size="supporting" weight="emphasis" style={{ overflowWrap: 'anywhere' }}>
          {agent ? <Link href={APP_ROUTES.agents.detail(agent.slug)}>{label}</Link> : label}
        </Text>
        {agent && !open && (
          <Text as="span" size="caption" color="subtle" truncate>
            {modelWords(agent)}
          </Text>
        )}
      </Stack>
      {agent?.can_run && agent.state === 'active' && (
        <Button asChild variant="outline" size="xs">
          <Link href={APP_ROUTES.chatWith(agent.slug)} aria-label={`Start a run of ${label}`}>
            <Icon name="play" size="2xs" />
            Start run
          </Link>
        </Button>
      )}
      {agent && (
        <CollapsibleTrigger asChild>
          <Button variant="ghost" size="icon-sm" aria-label={`Details of ${label}`}>
            <Icon name="chevron-right" size="2xs" rotate={open ? 90 : 0} />
          </Button>
        </CollapsibleTrigger>
      )}
    </Stack>
  );
  if (!agent) return head;
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      {head}
      <CollapsibleContent>{open && <Details agent={agent} />}</CollapsibleContent>
    </Collapsible>
  );
}

/** One agent shows its details at once. Several start folded, so that the reader sees who they are first. */
export function StepAgents({ agents }: { agents: FlowAgent[] }) {
  return agents.map((a) => <StepAgent key={a.name} of={a} folded={agents.length > 1} />);
}

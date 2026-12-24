'use client';

/**
 * @tier 3 — dashboard-scoped. What a new install still lacks: a model provider, GitHub, a first agent
 * and a role that lets colleagues use a model. Each step is for the people who may do it, and all of them go when dismissed.
 */
import { useEffect, useState } from 'react';
import Link from 'next/link';
import { Anchor, Button, Card, Heading, Stack, Text } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { useHasScope, useTenantLocked } from '../../_components/permissions-provider';
import { usePreferences } from '../../_preferences/preferences-context';

interface Step {
  id: 'provider' | 'github' | 'agent' | 'roles';
  title: string;
  detail: string;
  href: string;
}

const STEPS: Step[] = [
  {
    id: 'provider',
    title: 'Add a model provider',
    detail: 'Agents need a model to run.',
    href: APP_ROUTES.modelGateway.catalog,
  },
  {
    id: 'github',
    title: 'Connect GitHub',
    detail: 'Events start agents, and agents work on your repositories.',
    href: APP_ROUTES.integrations.list,
  },
  {
    id: 'agent',
    title: 'Create your first agent',
    detail: 'Give it instructions and tools.',
    href: APP_ROUTES.agents.new,
  },
  {
    id: 'roles',
    title: 'Give colleagues a role with a model scope',
    detail: 'Without one they cannot run a model. Add it under Policy, Roles.',
    href: APP_ROUTES.policy.roles,
  },
];

async function read(url: string): Promise<unknown> {
  const res = await fetch(url, { cache: 'no-store' });
  if (!res.ok) throw new Error(`${url}: ${res.status}`);
  return res.json();
}

/** A scope that lets a person use a model: inference:use, or one of a family or a model. */
const isModelScope = (scope: string) => scope.startsWith('inference:') && scope.endsWith(':use');

/**
 * Whether the step is still open. It is not when it is done, when the console does not take that
 * change, or when it cannot be told: a step is never offered on a guess.
 */
async function isOpen(id: Step['id']): Promise<boolean> {
  try {
    if (id === 'provider') {
      const body = (await read('/api/catalog/providers')) as {
        data?: unknown[];
        api_authoring?: boolean;
      };
      return body.api_authoring === true && body.data?.length === 0;
    }
    if (id === 'github') {
      const { data } = (await read(ApiRoute.integrations.list())) as {
        data?: { integrations?: { provider: string }[]; apiAuthoring?: boolean };
      };
      return (
        data?.apiAuthoring === true && !data.integrations?.some((i) => i.provider === 'github')
      );
    }
    if (id === 'roles') {
      const { data } = (await read('/api/policy/roles')) as {
        data?: { roles?: { reserved?: boolean; scopes: string[] }[] };
      };
      const roles = data?.roles;
      return roles !== undefined && !roles.some((r) => !r.reserved && r.scopes.some(isModelScope));
    }
    const body = (await read('/api/agents/types')) as { data?: unknown[] };
    return body.data?.length === 0;
  } catch {
    return false;
  }
}

export function SetupSteps() {
  const { preferences, updatePreferences } = usePreferences();
  const dismissed = preferences.setup.stepsDismissed;
  const mayProvider = useHasScope('platform:catalog:write');
  const mayGithub = useHasScope('platform:integrations:write');
  const locked = useTenantLocked();
  // Either kind of agent is a first agent, as on the Agents page.
  const mayDelegated = useHasScope('agents:types:delegated:write');
  const mayAutonomous = useHasScope('agents:types:autonomous:write');
  const mayAgent = (mayDelegated || mayAutonomous) && !locked;
  const mayRoles = useHasScope('platform:roles:write') && !locked;
  const [open, setOpen] = useState<Step[]>([]);

  useEffect(() => {
    if (dismissed) return;
    const may = { provider: mayProvider, github: mayGithub, agent: mayAgent, roles: mayRoles };
    let current = true;
    void Promise.all(
      STEPS.map(async (step) => (may[step.id] && (await isOpen(step.id)) ? step : null)),
    ).then((found) => {
      if (current) setOpen(found.filter((step) => step !== null));
    });
    return () => {
      current = false;
    };
  }, [dismissed, mayProvider, mayGithub, mayAgent, mayRoles]);

  if (dismissed || open.length === 0) return null;

  return (
    <Card>
      <Stack gap="cozy" padding="comfortable">
        <Stack direction="horizontal" align="center" justify="between" gap="snug">
          <Heading variant="section">Finish setting up</Heading>
          <Button
            variant="ghost"
            size="sm"
            onClick={() =>
              updatePreferences((prev) => ({ ...prev, setup: { stepsDismissed: true } }))
            }
          >
            Dismiss
          </Button>
        </Stack>
        {open.map((step) => (
          <Stack key={step.id} gap="none">
            <Anchor asChild>
              <Link href={step.href}>{step.title}</Link>
            </Anchor>
            <Text size="caption" color="muted">
              {step.detail}
            </Text>
          </Stack>
        ))}
      </Stack>
    </Card>
  );
}

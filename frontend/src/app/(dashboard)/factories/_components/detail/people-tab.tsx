'use client';

/**
 * @tier 3: factories-scoped. Who has access to a factory. A role given here is a grant of this factory alone, so it is changed
 * and taken away here. Access that comes from elsewhere is listed below, with where it is changed.
 */

import { useCallback, useEffect, useState, type ReactNode } from 'react';
import Link from 'next/link';
import {
  Alert,
  Anchor,
  Button,
  Card,
  CardContent,
  ConfirmDialog,
  EmptyState,
  Heading,
  Icon,
  IconTile,
  NativeSelect,
  Skeleton,
  Stack,
  Text,
} from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { Factory, FactoryPeople, FactoryPerson } from '@keelgate/shared/api';
import { useMayGiveRoles } from '../../_hooks/use-may-give-roles';
import { FACTORY_ROLES, ROLE_WORDS, isFactoryRole } from '../../_lib/factory-words';
import { readPeople, removeRole, setRole } from '../../_services/factories-api';
import { AddPersonDialog } from './add-person-dialog';

/** One row: who, and at the end what they are. */
function Row({
  icon,
  name,
  detail,
  children,
}: {
  icon: 'user' | 'users';
  name: string;
  detail?: string | undefined;
  children: ReactNode;
}) {
  return (
    <Stack
      direction="horizontal"
      align="center"
      justify="between"
      gap="snug"
      wrap
      minWidth="none"
      role="listitem"
    >
      <Stack direction="horizontal" align="center" gap="cozy" minWidth="none">
        <IconTile>
          <Icon name={icon} size="sm" label="" />
        </IconTile>
        <Stack gap="none" minWidth="none">
          <Text size="supporting" weight="emphasis" style={{ overflowWrap: 'anywhere' }}>
            {name}
          </Text>
          {detail && (
            <Text size="caption" color="muted">
              {detail}
            </Text>
          )}
        </Stack>
      </Stack>
      <Stack direction="horizontal" align="center" gap="tight">
        {children}
      </Stack>
    </Stack>
  );
}

export function PeopleTab({ factory }: { factory: Factory }) {
  const mayGive = useMayGiveRoles(factory.id);
  const [found, setFound] = useState<FactoryPeople | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<FactoryPerson | null>(null);

  const load = useCallback(
    () =>
      readPeople(factory.id).then((res) => {
        if (res.ok) setFound(res.data);
        setError(res.ok ? null : res.message);
      }),
    [factory.id],
  );
  useEffect(() => void load(), [load]);

  async function change(id: string, send: ReturnType<typeof setRole | typeof removeRole>) {
    setBusy(id);
    setProblem(null);
    const res = await send;
    if (res.ok) await load();
    else setProblem(res.message);
    setBusy(null);
    return res.ok;
  }

  if (!found) {
    return error ? (
      <Stack role="alert">
        <EmptyState
          icon="triangle-alert"
          title="People did not load"
          description={error}
          action={
            <Button variant="outline" size="sm" onClick={() => void load()}>
              Try again
            </Button>
          }
        />
      </Stack>
    ) : (
      <Stack gap="snug" role="status" aria-label="Loading people" aria-busy="true">
        <Skeleton shape="block" width="full" size="md" />
        <Skeleton shape="block" width="full" size="md" />
      </Stack>
    );
  }

  const nameOf = (id: string) => found.names[id] || id;
  const add = mayGive && (
    <Button variant="outline" size="sm" onClick={() => setAdding(true)}>
      <Icon name="plus" size="xs" />
      Add person
    </Button>
  );

  return (
    <Stack gap="relaxed">
      {problem && <Alert variant="error">{problem}</Alert>}
      {error && (
        <Text size="caption" color="muted" role="alert">
          This may be out of date. {error}
        </Text>
      )}
      {found.people.length === 0 ? (
        <EmptyState
          icon="users"
          title="Nobody was added yet"
          description="Give people access to this factory alone. It follows the factory: they see an agent that joins, and no longer one that leaves."
          action={add || undefined}
        />
      ) : (
        <Stack gap="snug">
          <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
            <Text size="supporting" weight="emphasis">
              Added to this factory
            </Text>
            {add}
          </Stack>
          <Card>
            <CardContent padded>
              <Stack gap="comfortable" role="list" aria-label="Added to this factory">
                {found.people.map((p) => (
                  <Row
                    key={p.principal_id}
                    icon="user"
                    name={nameOf(p.principal_id)}
                    detail={ROLE_WORDS[p.role].says}
                  >
                    {mayGive ? (
                      <>
                        <NativeSelect
                          aria-label={`Role of ${nameOf(p.principal_id)}`}
                          value={p.role}
                          disabled={busy !== null}
                          onChange={(e) => {
                            const next = e.target.value;
                            if (isFactoryRole(next))
                              void change(
                                p.principal_id,
                                setRole(factory.id, p.principal_id, next),
                              );
                          }}
                        >
                          {FACTORY_ROLES.map((role) => (
                            <option key={role} value={role}>
                              {ROLE_WORDS[role].title}
                            </option>
                          ))}
                        </NativeSelect>
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          disabled={busy !== null}
                          aria-label={`Remove ${nameOf(p.principal_id)}`}
                          onClick={() => setRemoving(p)}
                        >
                          <Icon name="trash" size="2xs" label="" />
                        </Button>
                      </>
                    ) : (
                      <Text size="supporting">{ROLE_WORDS[p.role].title}</Text>
                    )}
                  </Row>
                ))}
              </Stack>
            </CardContent>
          </Card>
        </Stack>
      )}

      {found.wider.length + found.groups.length > 0 && (
        <Stack gap="snug">
          <Stack gap="tight">
            <Heading variant="label" level={2}>
              Access from elsewhere
            </Heading>
            <Text size="caption" color="muted">
              These reach the factory by a grant or a role of the organization. Change them under{' '}
              <Anchor asChild>
                <Link href={APP_ROUTES.policy.grants}>Grants</Link>
              </Anchor>{' '}
              and{' '}
              <Anchor asChild>
                <Link href={APP_ROUTES.policy.roles}>Roles</Link>
              </Anchor>
              .
            </Text>
          </Stack>
          <Card>
            <CardContent padded>
              <Stack gap="comfortable" role="list" aria-label="Access from elsewhere">
                {found.wider.map((p) => (
                  <Row
                    key={p.principal_id}
                    icon="user"
                    name={nameOf(p.principal_id)}
                    detail="By another grant"
                  >
                    <Text size="supporting">{ROLE_WORDS[p.role].title}</Text>
                  </Row>
                ))}
                {found.groups.map((g) => (
                  <Row
                    key={g.name}
                    icon="users"
                    name={g.name}
                    detail={g.reserved ? 'A role that is built in' : 'A role of the organization'}
                  >
                    <Text size="supporting">{ROLE_WORDS[g.role].title}</Text>
                  </Row>
                ))}
              </Stack>
            </CardContent>
          </Card>
        </Stack>
      )}

      {adding && (
        <AddPersonDialog
          factory={factory}
          known={found.people.map((p) => p.principal_id)}
          onClose={() => setAdding(false)}
          onAdded={() => {
            setAdding(false);
            void load();
          }}
        />
      )}
      {removing && (
        <ConfirmDialog
          open
          title="Remove access"
          description={`${nameOf(removing.principal_id)} loses the role in ${factory.name}. What they hold by other grants and roles stays.`}
          confirmLabel="Remove"
          confirming={busy !== null}
          error={problem}
          onConfirm={() =>
            void change(removing.principal_id, removeRole(factory.id, removing.principal_id)).then(
              (ok) => ok && setRemoving(null),
            )
          }
          onClose={() => setRemoving(null)}
        />
      )}
    </Stack>
  );
}

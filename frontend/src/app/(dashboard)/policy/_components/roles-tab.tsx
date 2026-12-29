'use client';

/**
 * @tier 3 — policy-scoped. The roles of the tenant: a table, with cards as its second view, and rows
 * below the width a table needs. A role opens in a dialog.
 */

import { useMemo, useState } from 'react';
import { useRouter } from 'next/navigation';
import {
  Badge,
  Button,
  Card,
  CardContent,
  CardFooter,
  CardHeader,
  ConfirmDialog,
  EmptyState,
  Grid,
  Icon,
  Input,
  Stack,
  Text,
} from '@keelgate/hades';
import {
  LocalTime,
  ManagedInGitBadge,
  ManagedInGitCallout,
  PageHeader,
  PermissionHint,
  RecordCard,
  RecordCardList,
  SmartTable,
  ViewToggle,
  scopeColumnFilter,
  useFitsTable,
  type DataTableColumn,
  type ScopeOption,
  type ViewMode,
} from '@keelgate/components';
import { isDeclared } from '@keelgate/lib/declarative';
import type { RoleEntry } from '../_types';
import { deleteRoleAction } from '../_actions/roles';
import { useHasScope, useTenantLocked } from '../../_components/permissions-provider';
import { roleBudgetWords } from '../_utils/scope-groups';
import { CreateRoleWizard } from './create-role-wizard';
import { DidNotLoad } from './did-not-load';
import { RoleEditModal } from './role-edit-modal';
import { RoleMenu, roleLock, type RoleActions, type RoleLock } from './role-lock';
import { RoleViewModal } from './role-view-modal';
import { ScopeSummary } from './scope-groups';

export const ROLES_DESCRIPTION = 'Turn the role names from sign-in into scopes.';

const ABOUT =
  'Your identity provider sends role names at sign-in. A role here turns such a name into scopes. People with several roles get the scopes of all.';

const NO_MATCH = 'No roles match your search.';

interface RolesTabProps {
  initialRoles: RoleEntry[];
  availableScopes: string[];
  /** The vocabulary entries behind `availableScopes`, for grouping and descriptions. */
  scopeOptions?: ScopeOption[];
  /** Set when the scope vocabulary failed to load. The editor shows it in place of a full picker. */
  scopesError?: string | null;
  initialError: string | null;
}

// ── Parts ────────────────────────────────────────────────────────────────────

/** What sets a role apart from one a person can change. */
function Marks({ role }: { role: RoleEntry }) {
  return (
    <>
      {role.reserved === true && (
        <Badge variant="secondary" size="sm">
          Reserved
        </Badge>
      )}
      {isDeclared(role) && <ManagedInGitBadge repository={role.repository} />}
    </>
  );
}

function Budget({ role, none = 'None' }: { role: RoleEntry; none?: string }) {
  const budget = roleBudgetWords(role.budget);
  if (!budget)
    return (
      <Text size="supporting" color="muted">
        {none}
      </Text>
    );
  return (
    <Stack gap="none" minWidth="none">
      <Text size="supporting" tabular truncate>
        {budget.amount}
      </Text>
      <Text size="caption" color="subtle" truncate>
        {budget.applies}
      </Text>
    </Stack>
  );
}

interface ListProps extends RoleActions {
  roles: RoleEntry[];
  lockOf: (role: RoleEntry) => RoleLock | null;
}

// ── Table ────────────────────────────────────────────────────────────────────

function RoleTable({ roles, lockOf, toggle, ...actions }: ListProps & { toggle: React.ReactNode }) {
  const columns: DataTableColumn<RoleEntry>[] = [
    {
      id: 'role',
      header: 'Role',
      gridWidth: 'minmax(0, 1.5fr)',
      minWidth: '16rem',
      locked: true,
      sortable: true,
      sortAccessor: (r) => r.role,
      // The marks go under the name, so a repository's address never squeezes it.
      cell: (r) => (
        <Stack gap="tight" minWidth="none" align="start">
          <Stack minWidth="none" maxWidth="full">
            <Text size="supporting" mono weight="emphasis" truncate title={r.role}>
              {r.role}
            </Text>
          </Stack>
          <Marks role={r} />
        </Stack>
      ),
    },
    {
      id: 'scopes',
      header: 'Scopes',
      gridWidth: 'minmax(0, 2fr)',
      minWidth: '18rem',
      filter: scopeColumnFilter(roles, (r) => r.scopes ?? []),
      cell: (r) => <ScopeSummary scopes={r.scopes ?? []} />,
    },
    {
      id: 'budget',
      header: 'Budget',
      gridWidth: '11rem',
      minWidth: '10rem',
      cell: (r) => <Budget role={r} />,
    },
    {
      id: 'created',
      header: 'Created',
      gridWidth: '7rem',
      minWidth: '6rem',
      sortable: true,
      sortAccessor: (r) => r.created_at ?? '',
      cell: (r) => (
        <Text size="supporting" color="muted">
          {r.created_at ? <LocalTime at={r.created_at} /> : 'Built in'}
        </Text>
      ),
    },
    {
      id: 'actions',
      header: '',
      pinEnd: true,
      locked: true,
      gridWidth: '3.5rem',
      cell: (r) => <RoleMenu role={r} lock={lockOf(r)} {...actions} />,
    },
  ];

  return (
    <SmartTable
      tableId="policyRoles"
      data={roles}
      columns={columns}
      getRowKey={(r) => r.id}
      noun="roles"
      searchPlaceholder="Search roles…"
      searchFn={(r, q) =>
        r.role.toLowerCase().includes(q) ||
        (r.scopes ?? []).some((s) => s.toLowerCase().includes(q))
      }
      defaultSortId="role"
      defaultSortDir="asc"
      onRowClick={actions.onView}
      rowLabel={(r) => `Open role ${r.role}`}
      filteredEmptyMessage={NO_MATCH}
      toolbarActions={toggle}
    />
  );
}

// ── Cards ────────────────────────────────────────────────────────────────────

function RoleCards({ roles, lockOf, ...actions }: ListProps) {
  return (
    <Grid cols={{ base: 1, lg: 2 }} gap="comfortable">
      {roles.map((role) => (
        <Card key={role.id} column>
          <CardHeader compact>
            <Stack direction="horizontal" align="start" justify="between" gap="snug">
              <Stack gap="tight" minWidth="none" align="start">
                <Button
                  variant="ghost"
                  size="xs"
                  // The margin takes the button's padding back, so the name is level with the scopes.
                  style={{
                    height: 'auto',
                    whiteSpace: 'normal',
                    textAlign: 'left',
                    marginInlineStart: 'calc(var(--spacing) * -3)',
                  }}
                  onClick={() => actions.onView(role)}
                >
                  <Text
                    as="span"
                    size="supporting"
                    mono
                    weight="emphasis"
                    style={{ overflowWrap: 'anywhere' }}
                  >
                    {role.role}
                  </Text>
                </Button>
                <Marks role={role} />
              </Stack>
              <RoleMenu role={role} lock={lockOf(role)} {...actions} />
            </Stack>
          </CardHeader>
          <CardContent grow>
            <ScopeSummary scopes={role.scopes ?? []} resources={4} />
          </CardContent>
          <CardFooter compact justify="between">
            <Budget role={role} none="No budget" />
            {role.created_at && (
              <Text size="caption" color="subtle">
                Created <LocalTime at={role.created_at} />
              </Text>
            )}
          </CardFooter>
        </Card>
      ))}
    </Grid>
  );
}

// ── Rows ─────────────────────────────────────────────────────────────────────

function RoleRows({ roles, lockOf, ...actions }: ListProps) {
  return (
    <RecordCardList>
      {roles.map((role) => {
        const budget = roleBudgetWords(role.budget);
        return (
          <RecordCard
            key={role.id}
            title={role.role}
            mono
            label={`Open role ${role.role}`}
            onClick={() => actions.onView(role)}
            {...((role.reserved === true || isDeclared(role)) && {
              subtitle: (
                <Stack direction="horizontal" gap="snug" minWidth="none">
                  <Marks role={role} />
                </Stack>
              ),
            })}
            trailing={<RoleMenu role={role} lock={lockOf(role)} {...actions} />}
            fields={budget ? [{ label: 'Budget', value: budget.amount }] : []}
            footer={<ScopeSummary scopes={role.scopes ?? []} />}
          />
        );
      })}
    </RecordCardList>
  );
}

// ── Page ─────────────────────────────────────────────────────────────────────

export function RolesTab({
  initialRoles: roles,
  availableScopes,
  scopeOptions,
  scopesError = null,
  initialError,
}: RolesTabProps) {
  const router = useRouter();
  const canWrite = useHasScope('platform:roles:write');
  // A locked tenant takes its roles from the configuration repository.
  const locked = useTenantLocked();
  const fits = useFitsTable();
  const [view, setView] = useState<ViewMode>('list');
  const [search, setSearch] = useState('');
  const [viewing, setViewing] = useState<RoleEntry | null>(null);
  const [editing, setEditing] = useState<RoleEntry | null>(null);
  const [creating, setCreating] = useState(false);
  const [deleting, setDeleting] = useState<RoleEntry | null>(null);
  const [removing, setRemoving] = useState(false);
  const [deleteError, setDeleteError] = useState<string | null>(null);

  const found = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return roles;
    return roles.filter(
      (r) =>
        r.role.toLowerCase().includes(q) ||
        (r.scopes ?? []).some((s) => s.toLowerCase().includes(q)),
    );
  }, [roles, search]);

  const lockOf = (role: RoleEntry) => roleLock(role, { locked, canWrite });
  const actions: RoleActions = {
    onView: setViewing,
    onEdit: (role) => {
      setViewing(null);
      setEditing(role);
    },
    onDelete: (role) => {
      setViewing(null);
      setDeleting(role);
    },
  };

  async function remove(role: string) {
    setRemoving(true);
    setDeleteError(null);
    const result = await deleteRoleAction(role);
    setRemoving(false);
    if (!result.ok) {
      setDeleteError(result.message);
      return;
    }
    setDeleting(null);
    router.refresh();
  }

  const createButton = locked ? undefined : (
    <PermissionHint allowed={canWrite} action="create roles">
      <Button disabled={!canWrite} onClick={() => setCreating(true)}>
        <Icon name="plus" />
        Create role
      </Button>
    </PermissionHint>
  );

  const toggle = <ViewToggle viewMode={view} onToggle={setView} />;
  const cards = fits && view === 'cards';

  return (
    <Stack gap="comfortable">
      <PageHeader
        title="Roles"
        description={ROLES_DESCRIPTION}
        about={ABOUT}
        primaryAction={initialError === null && roles.length === 0 ? undefined : createButton}
      />

      {locked && <ManagedInGitCallout subject="Roles in this tenant" />}

      {initialError !== null ? (
        <DidNotLoad title="Roles did not load" description={initialError} />
      ) : roles.length === 0 ? (
        <EmptyState
          icon="user-check"
          title="No roles yet"
          description="A role turns a role name from sign-in into scopes."
          action={createButton}
        />
      ) : fits && !cards ? (
        <RoleTable roles={roles} lockOf={lockOf} toggle={toggle} {...actions} />
      ) : (
        <Stack gap="comfortable">
          <Stack direction="horizontal" align="center" justify="between" gap="snug">
            <Stack grow minWidth="none" maxWidth={{ base: 'full', md: 'card' }}>
              <Input
                type="search"
                placeholder="Search roles…"
                aria-label="Search roles"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                startAdornment={<Icon name="search" size="2xs" label="" />}
              />
            </Stack>
            {fits && toggle}
          </Stack>
          {found.length === 0 ? (
            <EmptyState icon="search-x" title="No matches" description={NO_MATCH} />
          ) : cards ? (
            <RoleCards roles={found} lockOf={lockOf} {...actions} />
          ) : (
            <RoleRows roles={found} lockOf={lockOf} {...actions} />
          )}
        </Stack>
      )}

      {viewing && (
        <RoleViewModal
          role={viewing}
          lock={lockOf(viewing)}
          onClose={() => setViewing(null)}
          onEdit={() => actions.onEdit(viewing)}
          onDelete={() => actions.onDelete(viewing)}
        />
      )}

      {editing && (
        <RoleEditModal
          key={editing.id}
          role={editing}
          availableScopes={availableScopes}
          scopeOptions={scopeOptions}
          scopesError={scopesError}
          onClose={() => setEditing(null)}
          onSaved={() => {
            setEditing(null);
            router.refresh();
          }}
        />
      )}

      <ConfirmDialog
        open={deleting !== null}
        title="Delete role?"
        description={
          deleting
            ? `People who sign in with "${deleting.role}" lose its scopes. This cannot be undone.`
            : ''
        }
        confirmLabel="Delete"
        confirming={removing}
        error={deleteError}
        onConfirm={() => deleting && void remove(deleting.role)}
        onClose={() => {
          setDeleting(null);
          setDeleteError(null);
        }}
      />

      {creating && (
        <CreateRoleWizard
          availableScopes={availableScopes}
          scopeOptions={scopeOptions}
          scopesError={scopesError}
          existingRoleNames={roles.map((r) => r.role)}
          onClose={() => setCreating(false)}
          // The wizard stays open on its success step; this only refreshes the list behind it.
          onCreated={() => router.refresh()}
        />
      )}
    </Stack>
  );
}

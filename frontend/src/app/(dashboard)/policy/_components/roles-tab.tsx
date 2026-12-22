'use client';

import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { useRouter } from 'next/navigation';
import {
  Alert,
  Badge,
  Button,
  ButtonGroup,
  Card,
  CardContent,
  CardFooter,
  CardHeader,
  SectionLabel,
  Grid,
  Icon,
  Input,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Stack,
  Text,
  Toggle,
  ToggleRow,
  EmptyState,
  ConfirmDialog,
} from '@keelgate/hades';
import { useBrand } from '@keelgate/theme/brand-provider';
import { LocalTime, PageHeader, SmartTable, useIsDesktop } from '@keelgate/components';
import type { DataTableColumn } from '@keelgate/components';
import type { RoleEntry } from '../_types';
import { upsertRoleAction, deleteRoleAction } from '../_actions/roles';
import { CreateRoleWizard } from './create-role-wizard';
import { useHasScope, useTenantLocked } from '../../_components/permissions-provider';
import { isDeclared, managedInGit } from '@keelgate/lib/declarative';
import { fmtUsd, fmtWindowSuffix } from '@keelgate/utils';
import { ScopeChipList, scopeColumnFilter } from '@keelgate/components';
import { ScopePicker } from '@keelgate/components';
import type { ScopeOption } from '@keelgate/components';
import { ViewToggle } from '@keelgate/components';
import { ManagedInGitBadge, ManagedInGitCallout, PermissionHint } from '@keelgate/components';
import { PolicyNote } from './policy-note';

// ── Props ────────────────────────────────────────────────────────────────────

interface RolesTabProps {
  initialRoles: RoleEntry[];
  availableScopes: string[];
  /** The vocabulary entries behind `availableScopes`, for grouping and descriptions. */
  scopeOptions?: ScopeOption[];
  /** Set when the scope vocabulary failed to load. The editor shows it in place of a full picker. */
  scopesError?: string | null;
  initialError: string | null;
}

// ── Component ────────────────────────────────────────────────────────────────

export function RolesTab({
  initialRoles,
  availableScopes,
  scopeOptions,
  scopesError = null,
  initialError,
}: RolesTabProps) {
  const router = useRouter();
  const { productName } = useBrand();
  const canWrite = useHasScope('platform:roles:write');
  // A locked tenant takes its roles from the configuration repository.
  const locked = useTenantLocked();
  const [roles, setRoles] = useState(initialRoles);
  const [error, setError] = useState(initialError);

  // Sync error state when parent re-renders with new error
  useEffect(() => {
    setError(initialError);
  }, [initialError]);
  const [search, setSearch] = useState('');
  const [preferredView, setViewMode] = useState<'cards' | 'list'>('cards');
  // The table needs room, so below `md` every role is a card and there is no toggle.
  const isDesktop = useIsDesktop();
  const viewMode = isDesktop ? preferredView : 'cards';
  const [editingRole, setEditingRole] = useState<RoleEntry | null>(null);
  const [creating, setCreating] = useState(false);
  const [deleteCandidate, setDeleteCandidate] = useState<RoleEntry | null>(null);
  const [deletingRole, setDeletingRole] = useState<string | null>(null);
  const [deleteError, setDeleteError] = useState<string | null>(null);

  useEffect(() => {
    setRoles(initialRoles);
  }, [initialRoles]);

  const filtered = useMemo(() => {
    if (!search) return roles;
    const q = search.toLowerCase();
    return roles.filter(
      (r) =>
        r.role.toLowerCase().includes(q) ||
        (r.scopes ?? []).some((s) => s.toLowerCase().includes(q)),
    );
  }, [roles, search]);

  const handleDeleteConfirm = useCallback(
    async (role: string) => {
      setDeletingRole(role);
      setDeleteError(null);
      const result = await deleteRoleAction(role);
      if (result.ok) {
        setDeleteCandidate(null);
        setDeletingRole(null);
        router.refresh();
      } else {
        setDeleteError(result.message);
        setDeletingRole(null);
      }
    },
    [router],
  );

  const createButton = locked ? undefined : (
    <PermissionHint allowed={canWrite} action="create roles">
      <Button size="sm" responsiveSize="lg" disabled={!canWrite} onClick={() => setCreating(true)}>
        <Icon name="plus" />
        Create role
      </Button>
    </PermissionHint>
  );

  return (
    <Stack gap="comfortable">
      {/* Header */}
      <PageHeader
        title="Roles"
        description="Map OIDC role names to platform scopes."
        actions={createButton}
      />

      {locked && <ManagedInGitCallout subject="Roles in this tenant" />}

      <PolicyNote>
        <Text size="caption" color="muted">
          Roles map OIDC role claims to platform scopes. When a human authenticates, {productName}{' '}
          resolves the union of scopes from all matching roles.
        </Text>
      </PolicyNote>

      {error && (
        <Alert variant="error">
          <Icon name="triangle-alert" color="status-error" />
          <Text size="caption" color="status-error">
            {error}
          </Text>
        </Alert>
      )}

      {/* Search + view toggle — card mode only; list mode toolbar is owned by DataTable */}
      {viewMode === 'cards' && (
        <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
          <Stack asChild grow maxWidth={{ base: 'full', md: 'card' }}>
            <Input
              type="search"
              placeholder="Search roles..."
              aria-label="Search roles"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          </Stack>
          {isDesktop ? <ViewToggle viewMode={viewMode} onToggle={setViewMode} /> : null}
        </Stack>
      )}

      {/* Content */}
      {viewMode === 'cards' ? (
        filtered.length === 0 ? (
          search ? (
            <EmptyState
              icon="search"
              title="No matches"
              description="No roles match your search. Try a different query."
            />
          ) : (
            <EmptyState
              icon="user-check"
              title="No roles yet"
              description="Roles map OIDC role claims to platform scopes. Create a role to define what permissions a role name grants."
              action={createButton}
            />
          )
        ) : (
          <RoleCardGrid
            roles={filtered}
            onEdit={setEditingRole}
            onDelete={setDeleteCandidate}
            canWrite={canWrite}
            locked={locked}
          />
        )
      ) : (
        <RoleTable
          roles={roles}
          onEdit={setEditingRole}
          onDelete={setDeleteCandidate}
          canWrite={canWrite}
          locked={locked}
          viewToggle={<ViewToggle viewMode={viewMode} onToggle={setViewMode} />}
        />
      )}

      {/* Delete confirmation modal */}
      <ConfirmDialog
        open={!!deleteCandidate}
        title="Delete Role"
        description={
          deleteCandidate
            ? `Remove the role "${deleteCandidate.role}" and all its scope mappings? This action cannot be undone.`
            : ''
        }
        confirmLabel="Delete"
        size="md"
        confirming={deletingRole === deleteCandidate?.role}
        error={deleteError}
        onConfirm={() => deleteCandidate && void handleDeleteConfirm(deleteCandidate.role)}
        onClose={() => {
          setDeleteCandidate(null);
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

      {/* Edit role modal */}
      {editingRole && (
        <EditRoleModal
          key={editingRole.id}
          editingRole={editingRole}
          availableScopes={availableScopes}
          scopeOptions={scopeOptions}
          scopesError={scopesError}
          onClose={() => setEditingRole(null)}
          onSaved={() => {
            setEditingRole(null);
            router.refresh();
          }}
        />
      )}
    </Stack>
  );
}

// ── Card grid view ──────────────────────────────────────────────────────────

function RoleCardGrid({
  roles,
  onEdit,
  onDelete,
  canWrite,
  locked,
}: {
  roles: RoleEntry[];
  onEdit: (role: RoleEntry) => void;
  onDelete: (role: RoleEntry) => void;
  canWrite: boolean;
  locked: boolean;
}) {
  return (
    <Grid cols={{ base: 1, lg: 2 }} gap="comfortable">
      {roles.map((role) => {
        const isReserved = role.reserved === true;
        const editable = !isReserved && !managedInGit(isDeclared(role), locked);
        const scopes = role.scopes ?? [];
        return (
          <Card key={role.id} column>
            <CardHeader compact>
              <Stack direction="horizontal" align="center" gap="tight" wrap>
                <Text size="caption" mono weight="emphasis" truncate title={role.role}>
                  {role.role}
                </Text>
                {isReserved && (
                  <Badge variant="secondary" size="sm">
                    reserved
                  </Badge>
                )}
                {isDeclared(role) && <ManagedInGitBadge repository={role.repository} />}
              </Stack>
            </CardHeader>

            <CardContent grow>
              {scopes.length === 0 ? (
                <Text size="caption" color="muted">
                  No scopes assigned
                </Text>
              ) : (
                <ScopeChipList scopes={scopes} max={8} />
              )}
            </CardContent>

            <CardFooter compact justify="between">
              <Stack direction="horizontal" align="center" gap="snug" wrap>
                <Text size="caption" color="muted" tabular>
                  {scopes.length} {scopes.length === 1 ? 'scope' : 'scopes'}
                </Text>
                {role.budget && (
                  <Text size="caption" color="muted">
                    {fmtUsd(role.budget.limit_usd ?? 0)}
                    {fmtWindowSuffix(role.budget.reset_cadence)}
                    {role.budget.pooled ? ' · pool' : ''}
                  </Text>
                )}
              </Stack>
              {!isReserved && (
                <Stack direction="horizontal" align="center" gap="snug" wrap>
                  {role.created_at && (
                    <Text size="caption" color="subtle">
                      Created <LocalTime at={role.created_at} />
                    </Text>
                  )}
                  {editable && (
                    <>
                      <PermissionHint allowed={canWrite} action="edit roles">
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          responsiveSize="icon"
                          disabled={!canWrite}
                          onClick={() => onEdit(role)}
                          aria-label="Edit role"
                        >
                          <Icon name="edit" size="2xs" />
                        </Button>
                      </PermissionHint>
                      <PermissionHint allowed={canWrite} action="delete roles">
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          responsiveSize="icon"
                          disabled={!canWrite}
                          onClick={() => onDelete(role)}
                          aria-label="Delete role"
                        >
                          <Icon name="trash" size="2xs" />
                        </Button>
                      </PermissionHint>
                    </>
                  )}
                </Stack>
              )}
            </CardFooter>
          </Card>
        );
      })}
    </Grid>
  );
}

// ── Table view ──────────────────────────────────────────────────────────────

function RoleTable({
  roles,
  onEdit,
  onDelete,
  canWrite,
  locked,
  viewToggle,
}: {
  roles: RoleEntry[];
  onEdit: (role: RoleEntry) => void;
  onDelete: (role: RoleEntry) => void;
  canWrite: boolean;
  locked: boolean;
  viewToggle: React.ReactNode;
}) {
  const columns = useMemo<DataTableColumn<RoleEntry>[]>(
    () => [
      {
        id: 'role',
        header: 'Role',
        gridWidth: '14rem',
        minWidth: '12rem',
        locked: true,
        sortable: true,
        sortAccessor: (r) => r.role,
        cell: (r) => {
          const isReserved = r.reserved === true;
          return (
            <Stack direction="horizontal" align="center" gap="tight">
              <Text size="caption" mono weight="emphasis">
                {r.role}
              </Text>
              {isReserved && (
                <Badge variant="secondary" size="sm">
                  reserved
                </Badge>
              )}
              {isDeclared(r) && <ManagedInGitBadge repository={r.repository} />}
            </Stack>
          );
        },
      },
      {
        id: 'scopes',
        header: 'Scopes',
        gridWidth: 'minmax(0, 3fr)',
        minWidth: '14rem',
        wrap: true,
        filter: scopeColumnFilter(roles, (r) => r.scopes ?? []),
        cell: (r) => <ScopeChipList scopes={r.scopes ?? []} maxRows={2} />,
      },
      {
        id: 'budget',
        header: 'Budget',
        gridWidth: '8rem',
        minWidth: '6rem',
        cell: (r) =>
          r.budget ? (
            <Text size="caption" color="muted">
              {fmtUsd(r.budget.limit_usd ?? 0)}
              {fmtWindowSuffix(r.budget.reset_cadence)}
              {r.budget.pooled ? ' · pool' : ''}
            </Text>
          ) : (
            <Text size="caption" color="subtle">
              —
            </Text>
          ),
      },
      {
        id: 'created',
        header: 'Created',
        gridWidth: '6rem',
        minWidth: '5.5rem',
        sortable: true,
        sortAccessor: (r) => r.created_at ?? '',
        cell: (r) => {
          const isReserved = r.reserved === true;
          return (
            <Text size="caption" color="subtle">
              {!isReserved && r.created_at ? <LocalTime at={r.created_at} /> : '—'}
            </Text>
          );
        },
      },
      {
        id: 'actions',
        header: '',
        pinEnd: true,
        locked: true,
        gridWidth: '5rem',
        cell: (r) => {
          // Reserved roles and roles managed in git offer no controls at all.
          if (r.reserved === true || managedInGit(isDeclared(r), locked)) return null;
          return (
            <Stack direction="horizontal" gap="tight">
              <PermissionHint allowed={canWrite} action="edit roles">
                <Button
                  variant="ghost"
                  size="icon-sm"
                  disabled={!canWrite}
                  onClick={(e) => {
                    e.stopPropagation();
                    onEdit(r);
                  }}
                  aria-label="Edit role"
                >
                  <Icon name="edit" size="2xs" />
                </Button>
              </PermissionHint>
              <PermissionHint allowed={canWrite} action="delete roles">
                <Button
                  variant="ghost"
                  size="icon-sm"
                  disabled={!canWrite}
                  onClick={(e) => {
                    e.stopPropagation();
                    onDelete(r);
                  }}
                  aria-label="Delete role"
                >
                  <Icon name="trash" size="2xs" />
                </Button>
              </PermissionHint>
            </Stack>
          );
        },
      },
    ],
    [onEdit, onDelete, canWrite, locked, roles],
  );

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
      emptyMessage="No roles yet."
      filteredEmptyMessage="No roles match your search."
      toolbarActions={viewToggle}
    />
  );
}

// ── Edit modal ───────────────────────────────────────────────────────────────

function EditRoleModal({
  editingRole,
  availableScopes,
  scopeOptions,
  scopesError,
  onClose,
  onSaved,
}: {
  editingRole: RoleEntry;
  availableScopes: string[];
  scopeOptions?: ScopeOption[];
  scopesError: string | null;
  onClose: () => void;
  onSaved: () => void;
}) {
  // Initialized from props; component is keyed so it remounts for each edit.
  const [roleName, setRoleName] = useState(editingRole.role);
  const [selectedScopes, setSelectedScopes] = useState<string[]>([...(editingRole.scopes ?? [])]);
  const [budgetEnabled, setBudgetEnabled] = useState(!!editingRole.budget);
  const [limitUSD, setLimitUSD] = useState(
    editingRole.budget?.limit_usd ? String(editingRole.budget.limit_usd) : '',
  );
  const [cadence, setCadence] = useState(editingRole.budget?.reset_cadence ?? 'monthly');
  const [pooled, setPooled] = useState(editingRole.budget?.pooled ?? false);
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState<string | null>(null);

  const handleSubmit = useCallback(async () => {
    if (!roleName || selectedScopes.length === 0) return;
    setSubmitting(true);
    setSubmitError(null);
    const budget =
      budgetEnabled && limitUSD
        ? { limit_usd: parseFloat(limitUSD), reset_cadence: cadence, pooled }
        : null;
    const result = await upsertRoleAction({
      role: roleName,
      scopes: selectedScopes,
      budget,
    });
    if (result.ok) {
      onSaved();
    } else {
      setSubmitError(result.message);
    }
    setSubmitting(false);
  }, [roleName, selectedScopes, budgetEnabled, limitUSD, cadence, pooled, onSaved]);

  return (
    <Modal open onClose={onClose} size="lg">
      <ModalHeader title="Edit Role" />
      <ModalBody flushY constrained>
        <Stack gap="comfortable">
          {/* Role name */}
          <Stack gap="tight">
            <SectionLabel>Role name</SectionLabel>
            <Input
              type="text"
              placeholder="e.g. ml-engineer"
              value={roleName}
              onChange={(e) => setRoleName(e.target.value)}
              disabled
            />
          </Stack>

          {/* Scopes */}
          <Stack gap="tight">
            <Stack direction="horizontal" align="center" gap="tight">
              <SectionLabel>Scopes</SectionLabel>
            </Stack>
            {scopesError && (
              <Text size="caption" color="subtle">
                {scopesError} Only the role&apos;s current scopes are listed.
              </Text>
            )}
            <ScopePicker
              options={scopesError ? undefined : scopeOptions}
              scopes={scopesError ? (editingRole.scopes ?? []) : availableScopes}
              selected={selectedScopes}
              onChange={setSelectedScopes}
            />
          </Stack>

          {/* Budget */}
          <Stack gap="snug">
            <ToggleRow
              label="Budget"
              description="Spend ceiling on this role"
              htmlFor="role-budget-toggle"
              control={
                <Toggle
                  id="role-budget-toggle"
                  checked={budgetEnabled}
                  onChange={setBudgetEnabled}
                />
              }
            />
            {budgetEnabled && (
              <Stack gap="snug">
                <Stack direction="horizontal" align="center" gap="snug" wrap>
                  <Input
                    type="number"
                    placeholder="e.g. 50"
                    startAdornment="$"
                    value={limitUSD}
                    onChange={(e) => setLimitUSD(e.target.value)}
                  />
                  <ButtonGroup>
                    <Button
                      variant="outline-muted"
                      size="sm"
                      selected={cadence === 'weekly'}
                      onClick={() => setCadence('weekly')}
                    >
                      Weekly
                    </Button>
                    <Button
                      variant="outline-muted"
                      size="sm"
                      selected={cadence === 'monthly'}
                      onClick={() => setCadence('monthly')}
                    >
                      Monthly
                    </Button>
                  </ButtonGroup>
                </Stack>
                <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
                  <Text size="caption" color="muted">
                    {pooled
                      ? 'Pooled: one shared pot for all members.'
                      : 'Per member: each principal with this role gets this limit.'}
                  </Text>
                  <ButtonGroup>
                    <Button
                      variant="outline-muted"
                      size="sm"
                      selected={!pooled}
                      onClick={() => setPooled(false)}
                    >
                      Per member
                    </Button>
                    <Button
                      variant="outline-muted"
                      size="sm"
                      selected={pooled}
                      onClick={() => setPooled(true)}
                    >
                      Pooled
                    </Button>
                  </ButtonGroup>
                </Stack>
              </Stack>
            )}
          </Stack>

          {submitError && (
            <Text color="status-error" size="caption">
              {submitError}
            </Text>
          )}
        </Stack>
      </ModalBody>
      <ModalFooter>
        <Button
          variant="outline"
          size="sm"
          responsiveSize="lg"
          onClick={onClose}
          disabled={submitting}
        >
          Cancel
        </Button>
        <Button
          size="sm"
          responsiveSize="lg"
          onClick={() => void handleSubmit()}
          disabled={submitting || !roleName || selectedScopes.length === 0}
        >
          {submitting ? 'Saving...' : 'Update Role'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

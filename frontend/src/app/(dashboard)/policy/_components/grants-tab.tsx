'use client';

/**
 * @tier 3 — policy-scoped. The grants of the tenant, a page at a time: a table, and rows below the
 * width a table needs. A person's grant can be revoked and its budget changed here; the others link
 * to what owns them. An API key can also be revoked from its grant's detail.
 */

import { useState } from 'react';
import { useRouter } from 'next/navigation';
import {
  Button,
  ConfirmDialog,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  EmptyState,
  Icon,
  Input,
  SegmentedControl,
  Stack,
  Text,
} from '@keelgate/hades';
import {
  LocalTime,
  PageHeader,
  PermissionHint,
  PrincipalBadge,
  RecordCard,
  RecordCardList,
  ScrollRow,
  SmartTable,
  principalLabel,
  scopeColumnFilter,
  useFitsTable,
  type DataTableColumn,
  type ScopeOption,
} from '@keelgate/components';
import type {
  PATAttributionEntry,
  PATGrantAttribution,
} from '../../model-gateway/_services/tokens-server';
import type { Grant, PrincipalType } from '../_types';
import { deleteGrantAction, revokeKeyAction } from '../_actions/grants';
import { useHasScope } from '../../_components/permissions-provider';
import { grantName, resolveGrantIdentity } from '../_utils/grant-identity';
import type { GrantIdentity, GrantSource } from '../_utils/grant-identity';
import { isGrantEditable } from '../_utils/grant-owner';
import { TYPE_FILTERS, grantBudgetLines } from '../_utils/grant-words';
import { CreateGrantWizard } from './create-grant-wizard';
import { DidNotLoad } from './did-not-load';
import { GrantBudgetModal } from './grant-budget-modal';
import { GrantDetailModal } from './grant-detail-modal';
import { GrantOwnerLink } from './grant-owner-link';
import { ScopeSummary } from './scope-groups';

export const GRANTS_DESCRIPTION = 'Scopes given to one person, agent, API key or trigger.';

const ABOUT =
  'A grant gives its scopes directly, however the principal signs in; a role gives them to everyone who signs in with its name. You create and revoke grants for people here. The others are written by the agent, API key or trigger they belong to, and are changed there.';

interface Row extends Grant {
  identity: GrantIdentity;
  name: string;
  detail?: string;
}

const matches = (row: Row, q: string) =>
  [
    row.name,
    row.detail,
    row.identity.email,
    row.identity.ownerName,
    row.identity.ownerEmail,
    row.principal_id,
    principalLabel(row.principal_type),
    ...row.scopes,
  ].some((text) => text?.toLowerCase().includes(q));

interface GrantsTabProps {
  initialGrants: Grant[];
  availableScopes: string[];
  /** The vocabulary entries behind `availableScopes`, so the wizard can group and describe them. */
  scopeOptions?: ScopeOption[];
  patAttribution: Record<string, PATGrantAttribution>;
  userAttribution: Record<string, PATAttributionEntry>;
  /** The trigger source behind each `trigger-source:<id>` principal. */
  sourceAttribution?: Record<string, GrantSource>;
  initialError: string | null;
  /** Set when the scope vocabulary failed to load; a grant cannot be created without it. */
  scopesError?: string | null;
  page: number;
  limit: number;
  /** How many grants match the type, across every page. */
  total: number;
  /** The one type the list is narrowed to. */
  type?: PrincipalType;
  /** How many grants each type has, when the figures could be read. */
  counts?: Partial<Record<PrincipalType, number>>;
}

interface Actions {
  onOpen: (row: Row) => void;
  onEditBudget: (row: Row) => void;
  onRevoke: (row: Row) => void;
}

// ── Parts ────────────────────────────────────────────────────────────────────

function Budget({ grant }: { grant: Grant }) {
  const lines = grantBudgetLines(grant.budget);
  if (lines.length === 0)
    return (
      <Text size="supporting" color="muted">
        None
      </Text>
    );
  return (
    <Stack gap="none" minWidth="none">
      {lines.map((line) => (
        <Text key={line} size="supporting" tabular truncate title={line}>
          {line}
        </Text>
      ))}
    </Stack>
  );
}

function GrantMenu({
  row,
  canRevoke,
  canBudget,
  onOpen,
  onEditBudget,
  onRevoke,
}: Actions & { row: Row; canRevoke: boolean; canBudget: boolean }) {
  return (
    // A press here, or in the menu it opens, must not also open the row.
    <Stack onClick={(e) => e.stopPropagation()}>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon-sm" aria-label={`Actions for ${row.name}`}>
            <Icon name="more-horizontal" size="2xs" label="" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem onSelect={() => onOpen(row)}>View</DropdownMenuItem>
          <DropdownMenuItem disabled={!canBudget} onSelect={() => onEditBudget(row)}>
            Edit budget
          </DropdownMenuItem>
          <DropdownMenuItem disabled={!canRevoke} onSelect={() => onRevoke(row)}>
            Revoke
          </DropdownMenuItem>
          {(!canBudget || !canRevoke) && (
            <Stack padding="cozy" style={{ maxWidth: '16rem' }}>
              <Text size="caption" color="muted">
                {[
                  ...(canBudget ? [] : ['Changing a budget needs platform:budgets:write.']),
                  ...(canRevoke ? [] : ['Revoking needs platform:grants:write.']),
                ].join(' ')}
              </Text>
            </Stack>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
    </Stack>
  );
}

// ── Page ─────────────────────────────────────────────────────────────────────

const NO_SOURCES: Record<string, GrantSource> = {};

export function GrantsTab({
  initialGrants,
  availableScopes,
  scopeOptions,
  patAttribution,
  userAttribution,
  sourceAttribution = NO_SOURCES,
  initialError,
  scopesError = null,
  page,
  limit,
  total,
  type,
  counts,
}: GrantsTabProps) {
  const router = useRouter();
  const canRevoke = useHasScope('platform:grants:write');
  const canBudget = useHasScope('platform:budgets:write');
  const fits = useFitsTable();
  const [search, setSearch] = useState('');
  const [creating, setCreating] = useState(false);
  const [viewing, setViewing] = useState<Row | null>(null);
  const [budgeting, setBudgeting] = useState<Row | null>(null);
  const [revoking, setRevoking] = useState<Row | null>(null);
  const [removing, setRemoving] = useState(false);
  const [revokeError, setRevokeError] = useState<string | null>(null);

  const rows: Row[] = initialGrants.map((grant) => {
    const identity = resolveGrantIdentity(
      grant,
      patAttribution,
      userAttribution,
      sourceAttribution,
    );
    return { ...grant, identity, ...grantName(grant, identity) };
  });
  const found = search.trim() ? rows.filter((r) => matches(r, search.trim().toLowerCase())) : rows;
  const paged = total > limit;
  // The API searches nothing but whole ids, so a search reads the grants on screen.
  const searchLabel = paged ? 'Search this page…' : 'Search grants…';

  const go = (next: { type?: PrincipalType; page?: number }) => {
    const params = new URLSearchParams();
    if (next.type) params.set('type', next.type);
    if (next.page && next.page > 1) params.set('page', String(next.page));
    router.push(`?${params.toString()}`);
  };

  const actions: Actions = {
    onOpen: setViewing,
    onEditBudget: (row) => {
      setViewing(null);
      setBudgeting(row);
    },
    onRevoke: (row) => {
      setViewing(null);
      setRevoking(row);
    },
  };

  async function revoke(row: Row) {
    setRemoving(true);
    setRevokeError(null);
    // A key's grant goes with the key, which identity revokes.
    const result =
      row.principal_type === 'PAT'
        ? await revokeKeyAction(row.principal_id)
        : await deleteGrantAction(row.id);
    setRemoving(false);
    if (!result.ok) {
      setRevokeError(result.message);
      return;
    }
    setRevoking(null);
    router.refresh();
  }

  const createButton = (
    <PermissionHint allowed={canRevoke} action="create grants">
      <Button disabled={!canRevoke || scopesError !== null} onClick={() => setCreating(true)}>
        <Icon name="plus" />
        Create grant
      </Button>
    </PermissionHint>
  );

  const owner = (row: Row) =>
    isGrantEditable(row) ? (
      <GrantMenu row={row} canRevoke={canRevoke} canBudget={canBudget} {...actions} />
    ) : (
      <GrantOwnerLink grant={row} source={sourceAttribution[row.principal_id]} />
    );

  const typeFilter = (
    <ScrollRow>
      <SegmentedControl
        aria-label="Filter by type"
        value={type ?? 'all'}
        onChange={(value) => go(value === 'all' ? {} : { type: value as PrincipalType })}
        options={[
          { value: 'all', label: 'All' },
          ...TYPE_FILTERS.map(({ value, label }) => ({
            value,
            label,
            ...(counts && { count: counts[value] ?? 0 }),
          })),
        ]}
      />
    </ScrollRow>
  );

  const noneOfType = type
    ? `No grants for ${TYPE_FILTERS.find((f) => f.value === type)!.noun}.`
    : 'No grants match your search.';

  const columns: DataTableColumn<Row>[] = [
    {
      id: 'principal',
      header: 'Principal',
      gridWidth: 'minmax(0, 1.4fr)',
      minWidth: '12rem',
      locked: true,
      sortable: true,
      sortAccessor: (r) => r.name,
      cell: (r) => (
        <Stack gap="none" minWidth="none">
          <Text size="supporting" weight="emphasis" truncate title={r.principal_id}>
            {r.name}
          </Text>
          {r.detail !== undefined && (
            <Text size="caption" color="subtle" truncate title={r.detail}>
              {r.detail}
            </Text>
          )}
        </Stack>
      ),
    },
    {
      id: 'type',
      header: 'Type',
      gridWidth: '6.5rem',
      minWidth: '6.5rem',
      cell: (r) => <PrincipalBadge type={r.principal_type} />,
    },
    {
      id: 'scopes',
      header: 'Scopes',
      gridWidth: 'minmax(0, 1.4fr)',
      minWidth: '13rem',
      filter: scopeColumnFilter(rows, (r) => r.scopes),
      cell: (r) => <ScopeSummary scopes={r.scopes} />,
    },
    {
      id: 'budget',
      header: 'Budget',
      gridWidth: '9rem',
      minWidth: '8.5rem',
      cell: (r) => <Budget grant={r} />,
    },
    {
      id: 'created',
      header: 'Created',
      gridWidth: '7rem',
      minWidth: '6rem',
      sortable: true,
      sortAccessor: (r) => r.created_at,
      cell: (r) => (
        <Text size="supporting" color="muted">
          <LocalTime at={r.created_at} />
        </Text>
      ),
    },
    {
      id: 'actions',
      header: '',
      pinEnd: true,
      locked: true,
      gridWidth: '8rem',
      align: 'right',
      cell: owner,
    },
  ];

  const list = () => {
    if (initialError !== null)
      return <DidNotLoad title="Grants did not load" description={initialError} />;
    if (total === 0 && !type)
      return (
        <EmptyState
          icon="shield-check"
          title="No grants yet"
          description="A grant gives a person, an agent, an API key or a trigger its scopes."
          action={createButton}
        />
      );
    if (fits)
      return (
        <SmartTable
          tableId="policyGrants"
          data={rows}
          columns={columns}
          getRowKey={(r) => r.id}
          noun="grants"
          quickFilters={typeFilter}
          onRowClick={actions.onOpen}
          rowLabel={(r) => `Open grant for ${r.name}`}
          searchPlaceholder={searchLabel}
          searchFn={matches}
          emptyMessage={noneOfType}
          filteredEmptyMessage="No grants match your search."
        />
      );
    return (
      <Stack gap="comfortable">
        <Stack gap="snug">
          <Stack>
            <Input
              type="search"
              placeholder={searchLabel}
              aria-label="Search grants"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              startAdornment={<Icon name="search" size="2xs" label="" />}
            />
          </Stack>
          {typeFilter}
        </Stack>
        {found.length === 0 ? (
          <EmptyState icon="search-x" title="No matches" description={noneOfType} />
        ) : (
          <RecordCardList>
            {found.map((row) => {
              const budget = grantBudgetLines(row.budget);
              return (
                <RecordCard
                  key={row.id}
                  title={row.name}
                  label={`Open grant for ${row.name}`}
                  onClick={() => actions.onOpen(row)}
                  subtitle={
                    <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
                      <PrincipalBadge type={row.principal_type} />
                      {row.detail !== undefined && (
                        <Text size="caption" color="subtle" truncate title={row.detail}>
                          {row.detail}
                        </Text>
                      )}
                    </Stack>
                  }
                  {...(isGrantEditable(row) && { trailing: owner(row) })}
                  fields={budget.length > 0 ? [{ label: 'Budget', value: budget.join(', ') }] : []}
                  footer={
                    <Stack gap="snug" align="start" minWidth="none">
                      <ScopeSummary scopes={row.scopes} />
                      {!isGrantEditable(row) && owner(row)}
                    </Stack>
                  }
                />
              );
            })}
          </RecordCardList>
        )}
      </Stack>
    );
  };

  const first = (page - 1) * limit + 1;

  return (
    <Stack gap="comfortable">
      <PageHeader
        title="Grants"
        description={GRANTS_DESCRIPTION}
        about={ABOUT}
        primaryAction={initialError === null && total === 0 && !type ? undefined : createButton}
      />

      {scopesError !== null && (
        <Text size="supporting" color="muted" role="status">
          {scopesError} Grants cannot be created until it loads.
        </Text>
      )}

      {list()}

      {initialError === null && paged && (
        <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
          <Text size="caption" color="muted" tabular>
            {first}–{Math.min(page * limit, total)} of {total}
          </Text>
          <Stack direction="horizontal" gap="snug">
            <Button
              variant="outline"
              size="sm"
              disabled={page <= 1}
              onClick={() => go({ type, page: page - 1 })}
            >
              Previous
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={page * limit >= total}
              onClick={() => go({ type, page: page + 1 })}
            >
              Next
            </Button>
          </Stack>
        </Stack>
      )}

      {viewing && (
        <GrantDetailModal
          grant={viewing}
          identity={viewing.identity}
          source={sourceAttribution[viewing.principal_id]}
          canRevoke={canRevoke}
          canBudget={canBudget}
          onEditBudget={() => actions.onEditBudget(viewing)}
          onRevoke={() => actions.onRevoke(viewing)}
          onClose={() => setViewing(null)}
        />
      )}

      {budgeting && (
        <GrantBudgetModal
          key={budgeting.id}
          grant={budgeting}
          name={budgeting.name}
          onClose={() => setBudgeting(null)}
          onSaved={() => {
            setBudgeting(null);
            router.refresh();
          }}
        />
      )}

      <ConfirmDialog
        open={revoking !== null}
        title={revoking?.principal_type === 'PAT' ? 'Revoke API key?' : 'Revoke grant?'}
        description={
          !revoking
            ? ''
            : revoking.principal_type === 'PAT'
              ? `${revoking.name} stops working at once, and so do agents started with it. Its owner has to create another.`
              : `${revoking.name} loses these scopes, and so do agents acting for them, unless a role or another grant still gives them. Gateways apply this within about 30 seconds. API keys keep their own grants.`
        }
        confirmLabel="Revoke"
        confirming={removing}
        error={revokeError}
        onConfirm={() => revoking && void revoke(revoking)}
        onClose={() => {
          setRevoking(null);
          setRevokeError(null);
        }}
      >
        {revoking && (
          <Stack paddingBlock="snug">
            <ScopeSummary scopes={revoking.scopes} resources={4} />
          </Stack>
        )}
      </ConfirmDialog>

      {creating && (
        <CreateGrantWizard
          availableScopes={availableScopes}
          scopeOptions={scopeOptions}
          onClose={() => setCreating(false)}
          onCreated={() => router.refresh()}
        />
      )}
    </Stack>
  );
}

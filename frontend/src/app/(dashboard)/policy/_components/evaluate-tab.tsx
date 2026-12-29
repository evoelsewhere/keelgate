'use client';

/**
 * @tier 3 — policy-scoped. Asks the enforced rules two questions: may someone do something, and
 * what may someone do. Neither changes anything.
 */

import { useState } from 'react';
import {
  Alert,
  Button,
  Card,
  CardContent,
  CardHeader,
  DataTable,
  EmptyState,
  FormField,
  Icon,
  Input,
  NativeSelect,
  Skeleton,
  Stack,
  Text,
  type DataTableColumn,
} from '@keelgate/hades';
import {
  PageHeader,
  PrincipalBadge,
  RecordCard,
  RecordCardList,
  principalLabel,
  useFitsTable,
  useIsWide,
} from '@keelgate/components';
import type { CheckResponse, PrincipalType, ScopesExplainResponse } from '../_types';
import { fetchPolicyScopesExplain, simulatePolicyCheck } from '../_services/policy-client';
import {
  decisionWords,
  scopeSources,
  type RoleScopes,
  type ScopeSource,
} from '../_utils/decision-words';

export const EVALUATE_DESCRIPTION =
  'Check what someone may do, with the same rules that are enforced.';

const ABOUT =
  'A check asks the rules that are enforced and changes nothing. The roles a person signs in with are known only for you; for anyone else, choose a role to check with. API keys cannot be checked here.';

/** The check and the lookup take these; an API key is not one of them. */
const TYPES: PrincipalType[] = ['HUMAN', 'AGENT', 'SERVICE'];

/** The rows of scopes a narrow screen shows before the rest are asked for. */
const SHOWN = 20;

interface EvaluateTabProps {
  /** The reader's own scopes, loaded with the page. */
  initialExplain: ScopesExplainResponse | null;
  availableScopes: string[];
  /** The tenant's roles, empty when they could not be read. */
  roles: RoleScopes[];
  initialError: string | null;
}

/** A labelled select for who is asked about. */
function TypeField({
  id,
  value,
  onChange,
}: {
  id: string;
  value: PrincipalType;
  onChange: (type: PrincipalType) => void;
}) {
  return (
    <Stack style={{ minWidth: '8rem' }}>
      <FormField id={id} label="Who">
        <NativeSelect value={value} onChange={(e) => onChange(e.target.value as PrincipalType)}>
          {TYPES.map((type) => (
            <option key={type} value={type}>
              {principalLabel(type)}
            </option>
          ))}
        </NativeSelect>
      </FormField>
    </Stack>
  );
}

// ── Can someone do something? ────────────────────────────────────────────────

interface Answer extends CheckResponse {
  asked: { scope: string; type: PrincipalType; role: string; id: string };
}

function Check({ scopes, roles }: { scopes: string[]; roles: RoleScopes[] }) {
  const wide = useIsWide();
  const [type, setType] = useState<PrincipalType>('HUMAN');
  const [id, setId] = useState('');
  const [scope, setScope] = useState('');
  const [role, setRole] = useState('');
  const [answer, setAnswer] = useState<Answer | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [checking, setChecking] = useState(false);

  // An answer is about the question as it stood, so any change takes it away.
  const change =
    <T,>(set: (value: T) => void) =>
    (value: T) => {
      set(value);
      setAnswer(null);
      setError(null);
    };

  const ready = id.trim() !== '' && scope !== '' && !checking;

  async function check() {
    if (!ready) return;
    const asked = { scope, type, role: type === 'HUMAN' ? role : '', id: id.trim() };
    const parts = scope.split(':');
    setChecking(true);
    setAnswer(null);
    setError(null);
    const result = await simulatePolicyCheck({
      principal_type: asked.type,
      principal_id: asked.id,
      roles: asked.role ? [asked.role] : undefined,
      resource: {
        type: parts[0]!,
        path: parts.length > 2 ? parts.slice(1, -1) : undefined,
      },
      action: parts.length > 1 ? parts.at(-1)! : '',
    });
    setChecking(false);
    if (result.data) setAnswer({ ...result.data, asked });
    else setError(result.error);
  }

  const groups = new Map<string, string[]>();
  for (const s of [...scopes].sort()) {
    const group = s.split(':')[0]!;
    groups.set(group, [...(groups.get(group) ?? []), s]);
  }

  return (
    <Card plain column>
      <CardHeader compact divider title="Can someone do something?" />
      <CardContent padded>
        <Stack gap="comfortable">
          <Stack
            direction={{ base: 'vertical', md: 'horizontal' }}
            {...(wide && { align: 'end' as const })}
            gap="snug"
            wrap
          >
            <TypeField id="check-type" value={type} onChange={change(setType)} />
            <Stack grow minWidth="none" style={{ flexBasis: wide ? '14rem' : 'auto' }}>
              <FormField id="check-id" label="Principal ID">
                <Input
                  value={id}
                  placeholder="As a grant shows it"
                  onChange={(e) => change(setId)(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') void check();
                  }}
                />
              </FormField>
            </Stack>
            <Stack grow minWidth="none" style={{ flexBasis: wide ? '14rem' : 'auto' }}>
              <FormField id="check-scope" label="Scope">
                <NativeSelect mono value={scope} onChange={(e) => change(setScope)(e.target.value)}>
                  <option value="">Choose a scope</option>
                  {[...groups].map(([group, inGroup]) => (
                    <optgroup key={group} label={group}>
                      {inGroup.map((s) => (
                        <option key={s} value={s}>
                          {s}
                        </option>
                      ))}
                    </optgroup>
                  ))}
                </NativeSelect>
              </FormField>
            </Stack>
            {type === 'HUMAN' && roles.length > 0 && (
              <Stack style={{ minWidth: '12rem' }}>
                <FormField id="check-role" label="With role">
                  <NativeSelect value={role} onChange={(e) => change(setRole)(e.target.value)}>
                    <option value="">No role chosen</option>
                    {roles.map((r) => (
                      <option key={r.role} value={r.role}>
                        {r.role}
                      </option>
                    ))}
                  </NativeSelect>
                </FormField>
              </Stack>
            )}
            <Button disabled={!ready} onClick={() => void check()}>
              {checking ? 'Checking…' : 'Check'}
            </Button>
          </Stack>

          {scopes.length === 0 && (
            <Text size="supporting" color="muted">
              The scope vocabulary did not load, so there is nothing to check.
            </Text>
          )}
          {error && <Alert variant="error">{error}</Alert>}

          {/* Always in the page, so that what arrives in it is announced. */}
          <Stack role="status" aria-live="polite" gap="tight" minWidth="none">
            {answer && (
              <>
                <Stack direction="horizontal" align="center" gap="snug">
                  <Icon
                    name={answer.allow ? 'circle-check' : 'circle-x'}
                    size="sm"
                    color={answer.allow ? 'status-healthy' : 'status-error'}
                    label=""
                  />
                  <Text size="body" weight="emphasis">
                    {answer.allow ? 'Allowed' : 'Denied'}
                  </Text>
                </Stack>
                <Text size="supporting" color="muted" style={{ overflowWrap: 'anywhere' }}>
                  {decisionWords(answer, answer.asked, roles)}
                </Text>
              </>
            )}
          </Stack>
        </Stack>
      </CardContent>
    </Card>
  );
}

// ── What can someone do? ─────────────────────────────────────────────────────

const COLUMNS: DataTableColumn<ScopeSource>[] = [
  {
    id: 'scope',
    header: 'Scope',
    gridWidth: 'minmax(0, 1.4fr)',
    minWidth: '14rem',
    sortable: true,
    sortAccessor: (row) => row.scope,
    cell: (row) => (
      <Text size="supporting" mono truncate title={row.scope}>
        {row.scope}
      </Text>
    ),
  },
  {
    id: 'from',
    header: 'From',
    gridWidth: 'minmax(0, 1fr)',
    minWidth: '10rem',
    cell: (row) => (
      <Text size="supporting" color="muted" truncate title={row.from}>
        {row.from}
      </Text>
    ),
  },
];

const matches = (row: ScopeSource, q: string) =>
  row.scope.toLowerCase().includes(q) || row.from.toLowerCase().includes(q);

function ScopeRows({ rows }: { rows: ScopeSource[] }) {
  const [search, setSearch] = useState('');
  const [all, setAll] = useState(false);
  const q = search.trim().toLowerCase();
  const found = q ? rows.filter((row) => matches(row, q)) : rows;
  const shown = all ? found : found.slice(0, SHOWN);
  return (
    <Stack gap="snug">
      {rows.length > SHOWN && (
        <Stack>
          <Input
            type="search"
            aria-label="Search scopes"
            placeholder="Search scopes…"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            startAdornment={<Icon name="search" size="2xs" label="" />}
          />
        </Stack>
      )}
      {found.length === 0 ? (
        <Text size="supporting" color="muted">
          No scope matches your search.
        </Text>
      ) : (
        <RecordCardList>
          {shown.map((row) => (
            <RecordCard
              key={row.scope}
              title={row.scope}
              mono
              subtitle={
                <Text size="caption" color="muted">
                  {row.from}
                </Text>
              }
            />
          ))}
        </RecordCardList>
      )}
      {found.length > shown.length && (
        <Stack align="start">
          <Button variant="outline" size="sm" onClick={() => setAll(true)}>
            Show all {found.length}
          </Button>
        </Stack>
      )}
    </Stack>
  );
}

function Result({ explain }: { explain: ScopesExplainResponse }) {
  const fits = useFitsTable();
  const rows = scopeSources(explain.effective_scopes, explain.from_roles, explain.from_grants);
  const type = explain.principal_type as PrincipalType;
  // The lookup of anyone but yourself reads grants only.
  const grantsOnly = type === 'HUMAN' && explain.from_roles.length === 0;
  return (
    <Stack gap="snug" minWidth="none">
      <Stack direction="horizontal" align="center" gap="snug" wrap minWidth="none">
        <PrincipalBadge type={type} />
        <Text size="supporting" mono style={{ overflowWrap: 'anywhere' }}>
          {explain.principal_id}
        </Text>
      </Stack>
      <Text size="supporting" color="muted">
        {rows.length === 1 ? '1 scope' : `${rows.length} scopes`}
        {grantsOnly && ', from grants. Sign-in roles are known only for you.'}
      </Text>
      {rows.length === 0 ? (
        <EmptyState
          bare
          icon="shield-off"
          title="No scopes"
          description="This principal may do nothing here."
        />
      ) : fits ? (
        <DataTable
          // A new principal starts on the first page, with no search.
          key={`${type}:${explain.principal_id}`}
          data={rows}
          columns={COLUMNS}
          getRowKey={(row) => row.scope}
          noun="scopes"
          columnToggle={false}
          searchPlaceholder="Search scopes…"
          searchFn={matches}
          filteredEmptyMessage="No scope matches your search."
          pagination={{ pageSizeOptions: [25, 100], defaultPageSize: 25 }}
        />
      ) : (
        <ScopeRows key={`${type}:${explain.principal_id}`} rows={rows} />
      )}
    </Stack>
  );
}

function Lookup({
  initialExplain,
  initialError,
}: Pick<EvaluateTabProps, 'initialExplain' | 'initialError'>) {
  const wide = useIsWide();
  const [type, setType] = useState<PrincipalType>(
    (initialExplain?.principal_type as PrincipalType) ?? 'HUMAN',
  );
  const [id, setId] = useState(initialExplain?.principal_id ?? '');
  const [explain, setExplain] = useState(initialExplain);
  const [error, setError] = useState(initialError);
  const [loading, setLoading] = useState(false);

  async function load(principalType?: PrincipalType, principalId?: string) {
    setLoading(true);
    setError(null);
    const result = await fetchPolicyScopesExplain(principalType, principalId);
    setLoading(false);
    setExplain(result.data);
    if (result.data) {
      setType(result.data.principal_type as PrincipalType);
      setId(result.data.principal_id);
    } else {
      setError(result.error);
    }
  }

  const ready = id.trim() !== '' && !loading;
  const lookUp = () => {
    if (ready) void load(type, id.trim());
  };

  return (
    <Card plain column>
      <CardHeader compact divider title="What can someone do?" />
      <CardContent padded>
        <Stack gap="comfortable" minWidth="none">
          <Stack
            direction={{ base: 'vertical', md: 'horizontal' }}
            {...(wide && { align: 'end' as const })}
            gap="snug"
            wrap
          >
            <TypeField id="lookup-type" value={type} onChange={setType} />
            <Stack grow minWidth="none" style={{ flexBasis: wide ? '14rem' : 'auto' }}>
              <FormField id="lookup-id" label="Principal ID">
                <Input
                  value={id}
                  placeholder="As a grant shows it"
                  onChange={(e) => setId(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') lookUp();
                  }}
                />
              </FormField>
            </Stack>
            <Button variant="outline" disabled={!ready} onClick={lookUp}>
              {loading ? 'Looking up…' : 'Look up'}
            </Button>
          </Stack>

          {error && (
            <Alert variant="error">
              <Stack gap="snug" align="start">
                <Text size="supporting">{error}</Text>
                <Button
                  variant="outline"
                  size="sm"
                  // With nothing typed, this reads the reader's own scopes again.
                  onClick={() => void (id.trim() ? load(type, id.trim()) : load())}
                >
                  Try again
                </Button>
              </Stack>
            </Alert>
          )}

          {loading ? (
            <Stack role="status" aria-label="Loading scopes">
              <Skeleton shape="block" size="xl" />
            </Stack>
          ) : (
            explain && <Result explain={explain} />
          )}
        </Stack>
      </CardContent>
    </Card>
  );
}

// ── Page ─────────────────────────────────────────────────────────────────────

export function EvaluateTab({
  initialExplain,
  availableScopes,
  roles,
  initialError,
}: EvaluateTabProps) {
  return (
    <Stack gap="loose">
      <PageHeader title="Evaluate" description={EVALUATE_DESCRIPTION} about={ABOUT} />
      <Check scopes={availableScopes} roles={roles} />
      <Lookup initialExplain={initialExplain} initialError={initialError} />
    </Stack>
  );
}

/** @tier 3 — mcp-authorize-scoped. The OAuth consent screen + its result states. */
'use client';

import { useEffect, useState } from 'react';
import {
  Alert,
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  FactList,
  Icon,
  IconTile,
  Stack,
  Text,
} from '@keelgate/hades';
import { onTenantSwitch, startTenantSwitch } from '@keelgate/lib/tenant-switch';
import type { TenantOption } from '@keelgate/server/auth-config';
import { useBrand } from '@keelgate/theme/brand-provider';

import { AuthShell } from '../../../_components/auth-shell';
import { ConsentTenantSwitch } from './consent-tenant-switch';

// ── Props (all fetched server-side, passed as serialisable data) ──────────────

export interface ConsentTool {
  name: string;
  /** Empty when the server gives none; the name then stands alone. */
  description: string;
  scope: string;
  granted: boolean;
}
export interface ConsentDomain {
  name: string;
  scope: string;
  tools: ConsentTool[];
}
export interface ConsentServer {
  name: string;
  displayName: string;
  endpoint: string;
}
export interface ConsentFlowProps {
  clientName: string;
  userEmail: string;
  /** The session's tenant, which the client will act in. */
  tenantName: string;
  tenants: TenantOption[];
  /** This consent request; a tenant switch returns here. */
  consentPath: string;
  server: ConsentServer | null;
  domains: ConsentDomain[];
  /** The technical values of the request, shown in Request details. */
  techRows: { label: string; value: string }[];
  /** The redirect address when it is not on this computer: it says who receives the access. */
  externalRedirect: string | null;
  /** POST endpoint (/api/mcp/authorize) with the OAuth params already in its query. */
  actionUrl: string;
  csrfToken: string;
}

type View = 'consent' | 'authorizing' | 'connected' | 'cancelling' | 'cancelled' | 'ended';

/** The screens of each decision: while the route is asked, and once it has answered. */
const SCREENS = {
  approve: { asking: 'authorizing', done: 'connected' },
  deny: { asking: 'cancelling', done: 'cancelled' },
} as const;

/** How long a refusal waits for its answer, so that a silent server does not hold the person here. */
const CANCEL_TIMEOUT_MS = 15_000;

/** How long a result shows before the browser goes to the client with it. */
const RESULT_MS = 1400;
/** The same for a session that ended: the person has to read how to go on. */
const ENDED_MS = 10_000;

/** A group of tools shows this many before "Show more". */
const FOLD_AFTER = 6;

/** A description stops after two lines, whatever it holds. */
const TWO_LINES = {
  display: '-webkit-box',
  WebkitBoxOrient: 'vertical',
  WebkitLineClamp: 2,
  overflow: 'hidden',
} as const;

/**
 * The first sentence of a tool's description: the rest is written for the model that calls it.
 * A full stop ends it only before a capital or the end, and not after "e.g." or "i.e.".
 */
function firstSentence(description: string): string {
  const [paragraph = ''] = description.trim().split(/\n\s*\n/);
  const text = paragraph.replace(/\s+/g, ' ');
  return /^.*?(?<!\be\.g|\bi\.e)[.!?](?=\s+[A-Z`"']|$)/.exec(text)?.[0] ?? text;
}

export function ConsentFlow(props: ConsentFlowProps) {
  const [view, setView] = useState<View>('consent');
  const [redirect, setRedirect] = useState('');
  const [failed, setFailed] = useState('');

  // Another tab moved the session to another tenant; reload so consent shows and binds the new one.
  useEffect(() => onTenantSwitch(() => window.location.reload()), []);

  function goLater(address: string, ms: number) {
    window.setTimeout(() => {
      window.location.href = address;
    }, ms);
  }

  async function decide(decision: 'approve' | 'deny') {
    const { asking, done } = SCREENS[decision];
    const notTold = `${props.clientName} was not told that you cancelled, and got no access. Press Cancel to try again, or close this window and stop the request in ${props.clientName}.`;
    setFailed('');
    setView(asking);
    try {
      const res = await fetch(props.actionUrl, {
        method: 'POST',
        headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
        body: new URLSearchParams({ decision, csrf_token: props.csrfToken }),
        ...(decision === 'deny' && { signal: AbortSignal.timeout(CANCEL_TIMEOUT_MS) }),
      });
      const body = (await res.json()) as { redirect?: string; error?: string };
      if (body.error === 'session_expired') {
        // The refusal for the client, when the route could give one.
        setRedirect(body.redirect ?? '');
        setView('ended');
        if (body.redirect) goLater(body.redirect, ENDED_MS);
        return;
      }
      if (!res.ok || !body.redirect) {
        setFailed(
          decision === 'deny'
            ? notTold
            : `Access was not given. Try again, or start the connection again from ${props.clientName}.`,
        );
        setView('consent');
        return;
      }
      setRedirect(body.redirect);
      setView(done);
      // Deliver the code or the refusal to the client after a beat on the result screen.
      goLater(body.redirect, RESULT_MS);
    } catch {
      setFailed(
        decision === 'deny'
          ? notTold
          : 'The server did not answer. Check your connection and try again.',
      );
      setView('consent');
    }
  }

  if (view === 'authorizing') {
    return (
      <AuthShell wide title="Authorising" description={`Sending you back to ${props.clientName}.`}>
        <Stack align="center" role="status" aria-label="Authorising">
          <Icon name="loader" size="lg" color="subtle" spin />
        </Stack>
      </AuthShell>
    );
  }
  if (view === 'cancelling') {
    return (
      <AuthShell
        wide
        title="Cancelling"
        description={`Telling ${props.clientName} that you gave no access.`}
      >
        <Stack align="center" role="status" aria-label="Cancelling">
          <Icon name="loader" size="lg" color="subtle" spin />
        </Stack>
      </AuthShell>
    );
  }
  if (view === 'ended') {
    const told = redirect !== '';
    return (
      <AuthShell
        wide
        title="Your session ended"
        description={
          told
            ? `${props.clientName} got no access. To connect it, start again from ${props.clientName} and sign in when you are asked.`
            : `${props.clientName} got no access and was not told. Sign in again to go back to its request.`
        }
      >
        <Button
          variant={told ? 'outline' : 'default'}
          fullWidth
          onClick={() => (window.location.href = told ? redirect : props.consentPath)}
        >
          {told ? 'Continue' : 'Sign in again'}
        </Button>
      </AuthShell>
    );
  }
  if (view === 'connected' || view === 'cancelled') {
    const back = `Return to ${props.clientName}. You can close this window.`;
    return (
      <AuthShell
        wide
        title={view === 'connected' ? `${props.clientName} is connected` : 'Request cancelled'}
        description={
          view === 'connected' ? back : `Access was not granted and nothing changed. ${back}`
        }
      >
        <Button variant="outline" fullWidth onClick={() => (window.location.href = redirect)}>
          Continue
        </Button>
      </AuthShell>
    );
  }

  return (
    <ConsentCard
      {...props}
      failed={failed}
      onApprove={() => void decide('approve')}
      onDeny={() => void decide('deny')}
    />
  );
}

// ── Consent state ─────────────────────────────────────────────────────────────

function ConsentCard({
  clientName,
  userEmail,
  tenantName,
  tenants,
  consentPath,
  server,
  domains,
  techRows,
  externalRedirect,
  failed,
  onApprove,
  onDeny,
}: ConsentFlowProps & { failed: string; onApprove: () => void; onDeny: () => void }) {
  const { productName } = useBrand();
  const serverName = server?.displayName.replace(/\s*MCP\s*$/i, '') || productName;
  const granted = domains.flatMap((d) => d.tools.filter((t) => t.granted));
  const noTool = server !== null && granted.length === 0;

  return (
    <AuthShell
      wide
      mark={
        <IconTile>
          <Icon name="zap" size="sm" />
        </IconTile>
      }
      title={`${clientName} wants to use your tools`}
      description={`It will act as you on the ${serverName} server.`}
    >
      <Stack gap="comfortable">
        <FactList
          stacked
          facts={[
            {
              label: 'Acting as',
              value: (
                <Stack direction="horizontal" align="center" justify="between" gap="snug">
                  <Stack gap="none" minWidth="none">
                    <Text as="span" size="supporting">
                      {userEmail}
                    </Text>
                    <Text as="span" size="supporting" color="muted">
                      {tenantName}
                    </Text>
                  </Stack>
                  {tenants.length > 1 && (
                    <ConsentTenantSwitch
                      tenants={tenants}
                      onSelect={(tenantId) =>
                        startTenantSwitch({
                          email: userEmail,
                          tenantId,
                          returnPath: consentPath,
                        })
                      }
                    />
                  )}
                </Stack>
              ),
            },
            ...(server === null
              ? []
              : [
                  {
                    label: 'Can use',
                    value: <Tools clientName={clientName} domains={domains} />,
                  },
                ]),
            { label: 'Access lasts', value: 'Until it expires. Then it asks you again.' },
          ]}
        />

        {externalRedirect !== null && (
          <Alert variant="warning">
            {/* The alert lays its children in a row; one column keeps the address under the words. */}
            <Stack gap="tight" minWidth="none" style={{ overflowWrap: 'anywhere' }}>
              <Text size="supporting">
                The access is sent to an address that is not on this computer:
              </Text>
              <Text size="supporting" mono>
                {externalRedirect}
              </Text>
            </Stack>
          </Alert>
        )}

        {failed !== '' && (
          <Alert variant="error">
            <Text size="supporting">{failed}</Text>
          </Alert>
        )}

        <Text size="supporting" color="muted">
          It only gets tools you can use yourself. Other servers ask separately.
        </Text>

        {/* Each takes half from a 400 px screen on; below that they stack, Allow first. */}
        <Stack direction="horizontal" wrap gap="snug">
          <Stack grow minWidth="form-field-sm">
            <Button
              variant={noTool ? 'outline' : 'default'}
              size="lg"
              fullWidth
              onClick={onApprove}
            >
              Allow access
            </Button>
          </Stack>
          <Stack grow minWidth="form-field-sm">
            <Button variant="outline" size="lg" fullWidth onClick={onDeny}>
              Cancel
            </Button>
          </Stack>
        </Stack>

        <RequestDetails
          techRows={techRows}
          scopes={granted.map((t) => t.scope).filter((s) => s !== '')}
        />
      </Stack>
    </AuthShell>
  );
}

/** What the client will be able to call, and how many tools it will not. */
function Tools({ clientName, domains }: { clientName: string; domains: ConsentDomain[] }) {
  const [showRest, setShowRest] = useState(false);
  const tools = domains.flatMap((d) => d.tools);
  const rest = tools.filter((t) => !t.granted);
  const groups = domains
    .map((d) => ({ name: d.name, tools: d.tools.filter((t) => t.granted) }))
    .filter((d) => d.tools.length > 0);
  const one = rest.length === 1;

  return (
    <Stack gap="cozy" align="start" minWidth="none">
      {groups.length === 0 && (
        <Text size="supporting">
          {tools.length === 0
            ? 'No tool. This server has none to offer.'
            : `No tool. You have none on this server, so ${clientName} would get none.`}
        </Text>
      )}
      {groups.map((group) => (
        <ToolGroup key={group.name} name={group.name} tools={group.tools} />
      ))}
      {rest.length > 0 && (
        <Stack gap="snug" align="start" minWidth="none">
          <Stack direction="horizontal" align="center" gap="snug" wrap>
            <Text as="span" size="supporting" color="muted">
              {rest.length} {groups.length > 0 && 'more '}
              {one ? 'tool is' : 'tools are'} not available to you
            </Text>
            <Button
              variant="ghost"
              size="sm"
              aria-expanded={showRest}
              aria-label={`${showRest ? 'Hide' : 'Show'} the ${
                one ? 'tool that is' : 'tools that are'
              } not available`}
              onClick={() => setShowRest((v) => !v)}
            >
              {showRest ? 'Hide' : 'Show'}
            </Button>
          </Stack>
          {showRest && rest.map((t) => <ToolLine key={t.name} tool={t} unavailable />)}
        </Stack>
      )}
    </Stack>
  );
}

/**
 * One tool: its name, which the server cannot word freely, and under it what the server says it
 * does.
 */
function ToolLine({ tool, unavailable = false }: { tool: ConsentTool; unavailable?: boolean }) {
  const about = firstSentence(tool.description);
  return (
    <Stack gap="none" minWidth="none">
      <Text as="span" size="supporting" mono {...(unavailable && { color: 'muted' as const })}>
        {tool.name}
      </Text>
      {about !== '' && (
        <Stack style={TWO_LINES}>
          <Text as="span" size="supporting" color="muted">
            {about}
          </Text>
        </Stack>
      )}
    </Stack>
  );
}

function ToolGroup({ name, tools }: { name: string; tools: ConsentTool[] }) {
  const [open, setOpen] = useState(false);
  const shown = open ? tools : tools.slice(0, FOLD_AFTER);

  return (
    <Stack gap="snug" align="start" minWidth="none">
      <Text as="span" size="supporting" weight="emphasis">
        {name.charAt(0).toUpperCase() + name.slice(1)}
      </Text>
      {shown.map((t) => (
        <ToolLine key={t.name} tool={t} />
      ))}
      {tools.length > shown.length && (
        <Button variant="ghost" size="sm" onClick={() => setOpen(true)}>
          Show {tools.length - shown.length} more
        </Button>
      )}
    </Stack>
  );
}

function RequestDetails({
  techRows,
  scopes,
}: {
  techRows: ConsentFlowProps['techRows'];
  scopes: string[];
}) {
  const [open, setOpen] = useState(false);
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <CollapsibleTrigger asChild>
        <Button variant="ghost" size="sm">
          Request details
          <Icon name={open ? 'chevron-up' : 'chevron-down'} size="2xs" />
        </Button>
      </CollapsibleTrigger>
      <CollapsibleContent>
        <FactList
          stacked
          facts={[
            ...techRows.map((row) => ({ label: row.label, value: row.value, mono: true })),
            ...(scopes.length === 0
              ? []
              : [
                  {
                    label: 'Tool scopes',
                    mono: true,
                    value: (
                      <Stack gap="none">
                        {scopes.map((scope) => (
                          <Text key={scope} as="span" size="supporting" mono>
                            {scope}
                          </Text>
                        ))}
                      </Stack>
                    ),
                  },
                ]),
          ]}
        />
      </CollapsibleContent>
    </Collapsible>
  );
}

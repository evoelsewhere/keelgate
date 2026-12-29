'use client';

/**
 * @tier 3 — model-gateway-scoped. Setup in three steps: choose a tool, run the one command that
 * connects it with a new key, then see its first request arrive.
 *
 * The key is only in this component's state: not in the address, storage or a log.
 */
import { useState, useSyncExternalStore } from 'react';
import Link from 'next/link';
import {
  Alert,
  Button,
  Callout,
  Code,
  CodeBlock,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  FormField,
  Heading,
  Icon,
  NativeSelect,
  SegmentedControl,
  Stack,
  StatusDot,
  StepConnector,
  StepDot,
  Text,
} from '@keelgate/hades';
import { useBrand } from '@keelgate/theme/brand-provider';
import { useApiHost } from '@keelgate/lib/api-host';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { brandIcon, PageHeader, ScrollRow } from '@keelgate/components';
import type { ScopeOption } from '@keelgate/components';
import { FRAMEWORK_PROVIDERS } from '@keelgate/shared/agent-frameworks';
import type { CreatePATRequest } from '@keelgate/shared/api';
import { useFirstRequest, type FirstRequest } from '../_hooks/use-first-request';
import { TOOL_LABELS, buildCommand, type CliSystem, type CliTool } from '../_lib/cli-setup';
import { keyScopes, missingScopes, modelsFor, type SetupModel } from '../_lib/setup-options';
import type { CreatePATResult } from '../_services/tokens-server';
import { GATEWAY_BASE_URL_FALLBACK } from '../_utils';
import { CreateApiKeyWizard } from './create-api-key-wizard';
import { SetupManual, isManualTool } from './setup-manual';

/** One of the page's three steps. */
function Step({
  number,
  title,
  isLast = false,
  children,
}: {
  number: number;
  title: string;
  isLast?: boolean;
  children: React.ReactNode;
}) {
  return (
    <Stack direction="horizontal" gap="comfortable" minWidth="none">
      <Stack align="center" gap="none" shrink>
        <StepDot state="pending">{number}</StepDot>
        {!isLast && <StepConnector />}
      </Stack>
      <Stack grow minWidth="none" gap="cozy" paddingBottom={isLast ? 'none' : 'spacious'}>
        <Heading variant="section">{title}</Heading>
        {children}
      </Stack>
    </Stack>
  );
}

const CLI_TOOLS = Object.entries(TOOL_LABELS).map(([value, label]) => {
  const icon = brandIcon(value);
  return { value, label, ...(icon && { icon: <Icon name={icon} size="2xs" /> }) };
});
const isCliTool = (value: string | undefined): value is CliTool =>
  CLI_TOOLS.some((t) => t.value === value);

/** How each tool changes the effort afterwards. */
const EFFORT_HINTS: Record<CliTool, React.ReactNode> = {
  'claude-code': (
    <>
      To change how much the model thinks, type <Code>/effort</Code> in Claude Code.
    </>
  ),
  codex: (
    <>
      To change how much the model thinks, edit <Code>model_reasoning_effort</Code> in{' '}
      <Code>config.toml</Code>.
    </>
  ),
  evo: (
    <>
      To change how much the model thinks, start Evo Harness with <Code>--thinking</Code> and a
      level, such as <Code>high</Code>.
    </>
  ),
};

const SYSTEM_LABELS: Record<CliSystem, string> = { posix: 'macOS or Linux', windows: 'Windows' };
const SYSTEMS = Object.entries(SYSTEM_LABELS).map(([value, label]) => ({ value, label }));

const EXPIRY_DAYS = [30, 90, 180, 365];
const DEFAULT_EXPIRY_DAYS = 90;

// The browser's host and system never change, so the stores have no subscription. Hydration uses
// the server snapshot, so the first paint matches the server's markup.
const subscribeNoop = () => () => {};
const guessSystem = (): CliSystem => (/Windows/.test(navigator.userAgent) ? 'windows' : 'posix');
const getServerSystem = (): CliSystem => 'posix';

/** A command that was made, with what it was made for: the choices may change afterwards. */
interface Made {
  command: string;
  tokenId: string;
  tool: CliTool;
  system: CliSystem;
  model: string;
}

function Waiting({ state, onCheckAgain }: { state: FirstRequest; onCheckAgain: () => void }) {
  return (
    <Stack gap="snug" align="start" role="status">
      <Stack direction="horizontal" align="center" gap="snug">
        {state === 'arrived' ? (
          <Icon name="check" color="status-healthy" />
        ) : (
          <StatusDot
            status={state === 'waiting' ? 'pending' : 'muted'}
            pulse={state === 'waiting'}
            aria-hidden
          />
        )}
        <Text size="supporting">
          {state === 'arrived'
            ? 'The first request arrived.'
            : state === 'waiting'
              ? 'Waiting for the first request'
              : 'No request with this key yet.'}
        </Text>
      </Stack>
      {state === 'stopped' && (
        <Button variant="outline" onClick={onCheckAgain}>
          Check again
        </Button>
      )}
    </Stack>
  );
}

export interface SetupTabProps {
  /** The `?tool=` of the address. */
  initialTool?: string;
  /** What the person can give a key; null when it did not load. */
  scopes: string[] | null;
  scopeOptions?: ScopeOption[];
  /** The models that can be called; null when they did not load. */
  models: SetupModel[] | null;
  /** Makes the key; the page passes the server action, a story a stand-in. */
  create: (request: CreatePATRequest) => Promise<CreatePATResult>;
}

export function SetupTab({ initialTool, scopes, scopeOptions, models, create }: SetupTabProps) {
  const { productName } = useBrand();
  const apiHost = useApiHost();
  const baseUrl = apiHost ? `https://${apiHost}` : GATEWAY_BASE_URL_FALLBACK;
  const guessed = useSyncExternalStore(subscribeNoop, guessSystem, getServerSystem);
  const [chosenSystem, setSystem] = useState<CliSystem | null>(null);
  const system = chosenSystem ?? guessed;
  const [tool, setTool] = useState<CliTool>(isCliTool(initialTool) ? initialTool : 'claude-code');
  const [manualTool, setManualTool] = useState(isManualTool(initialTool) ? initialTool : tool);
  // VS Code has no command, so its address opens the manual part.
  const [manualOpen, setManualOpen] = useState(initialTool === 'vscode');
  const [chosenModel, setModel] = useState('');
  const [days, setDays] = useState(DEFAULT_EXPIRY_DAYS);
  const [submitting, setSubmitting] = useState(false);
  const [failure, setFailure] = useState<string | null>(null);
  const [made, setMade] = useState<Made | null>(null);
  const [creating, setCreating] = useState(false);
  const first = useFirstRequest(made?.tokenId ?? null);

  const offered = modelsFor(tool, models ?? []);
  const model = offered.find((m) => m.id === chosenModel) ?? offered[0];
  const missing = scopes && model ? missingScopes(scopes, model.family) : [];

  // The address keeps the chosen tool, so a link or a reload comes back to it.
  const keepInAddress = (value: string) => window.history.replaceState(null, '', `?tool=${value}`);
  const chooseTool = (value: string) => {
    if (!isCliTool(value)) return;
    setTool(value);
    setManualTool(value);
    keepInAddress(value);
  };
  const chooseManualTool = (value: string) => {
    setManualTool(value);
    if (isCliTool(value)) setTool(value);
    keepInAddress(value);
  };

  const makeCommand = async () => {
    if (!model) return;
    setSubmitting(true);
    setFailure(null);
    try {
      const result = await create({
        name: `${TOOL_LABELS[tool]} on ${SYSTEM_LABELS[system]}`,
        expires_in_days: days,
        scopes: keyScopes(model.family),
      });
      if (!result.ok) {
        setFailure(result.message);
        return;
      }
      setMade({
        command: buildCommand({
          tool,
          system,
          baseUrl,
          key: result.pat.token,
          model: model.id,
          efforts: model.efforts,
          productName,
        }),
        tokenId: result.pat.id,
        tool,
        system,
        model: model.name,
      });
    } catch {
      setFailure('Could not create the key. Check your connection and try again.');
    } finally {
      setSubmitting(false);
    }
  };

  const blocked =
    scopes === null
      ? 'Your permissions did not load, so a key cannot be made here. Reload the page to try again.'
      : scopes.length === 0
        ? 'You have no permissions to give a key yet. An admin of your tenant can add them.'
        : models === null
          ? 'The models did not load. Reload the page to try again.'
          : !model
            ? `No model works with ${TOOL_LABELS[tool]} yet. It needs a model of a provider added under ${FRAMEWORK_PROVIDERS[tool]}.`
            : null;

  return (
    <Stack gap="spacious" style={{ maxWidth: '48rem' }}>
      <PageHeader
        title="Set up a tool"
        description="Connect your coding tool to the gateway with one command."
      />

      <Stack gap="none" minWidth="none">
        <Step number={1} title="Choose your tool">
          <Stack gap="comfortable" align="start" minWidth="none">
            <Stack
              direction={{ base: 'vertical', md: 'horizontal' }}
              align="start"
              gap="snug"
              wrap
              maxWidth="full"
              minWidth="none"
            >
              <ScrollRow>
                <SegmentedControl
                  aria-label="Tool"
                  options={CLI_TOOLS}
                  value={tool}
                  onChange={chooseTool}
                />
              </ScrollRow>
              <SegmentedControl
                aria-label="System"
                options={SYSTEMS}
                value={system}
                onChange={(value) => setSystem(value as CliSystem)}
              />
            </Stack>
            {blocked !== null ? (
              <Text size="supporting" color="muted">
                {blocked}
              </Text>
            ) : (
              <>
                <Stack direction="horizontal" gap="cozy" wrap maxWidth="full" minWidth="none">
                  <FormField id="setup-model" label="Model">
                    <NativeSelect value={model!.id} onChange={(e) => setModel(e.target.value)}>
                      {offered.map((m) => (
                        <option key={m.id} value={m.id}>
                          {m.name}
                        </option>
                      ))}
                    </NativeSelect>
                  </FormField>
                  <FormField id="setup-expiry" label="Key expires in">
                    <NativeSelect value={days} onChange={(e) => setDays(Number(e.target.value))}>
                      {EXPIRY_DAYS.map((n) => (
                        <option key={n} value={n}>
                          {n} days
                        </option>
                      ))}
                    </NativeSelect>
                  </FormField>
                </Stack>
                {model!.efforts.length > 0 && (
                  <Text size="supporting" color="muted">
                    {EFFORT_HINTS[tool]}
                  </Text>
                )}
                {missing.length > 0 ? (
                  <Alert variant="warning">
                    <Text size="supporting">
                      A key for this model needs <Code>{missing.join(', ')}</Code>, which you do not
                      have. An admin of your tenant can give it to you.
                    </Text>
                  </Alert>
                ) : (
                  <Text size="supporting" color="muted">
                    The command holds a new key and is shown once. If you leave this page, you need
                    a new one.
                  </Text>
                )}
                {failure !== null && <Alert variant="error">{failure}</Alert>}
                <Button
                  onClick={() => void makeCommand()}
                  disabled={submitting || missing.length > 0}
                >
                  <Icon name="key" size="2xs" />
                  Create key and show the command
                </Button>
              </>
            )}
          </Stack>
        </Step>

        <Step number={2} title="Run the command">
          {made === null ? (
            <Text size="supporting" color="muted">
              The command appears here.
            </Text>
          ) : (
            <Stack gap="snug" minWidth="none">
              <Text size="supporting" color="muted">
                For {TOOL_LABELS[made.tool]} with {made.model}. Paste it into{' '}
                {made.system === 'windows' ? 'PowerShell' : 'a bash or zsh terminal'}. It changes
                nothing if a setting of yours is already there, and says what to add instead.
              </Text>
              <CodeBlock
                key={made.tokenId}
                text={made.command}
                filename={made.system === 'windows' ? 'PowerShell' : 'Terminal'}
              />
              <Callout>
                <Text size="caption">
                  Copy it now. It holds your key, and leaving this page loses it. You can revoke the
                  key under Keys.
                </Text>
              </Callout>
            </Stack>
          )}
        </Step>

        <Step number={3} title="Check that it works" isLast>
          <Stack gap="snug" align="start">
            {made === null ? (
              <Text size="supporting" color="muted">
                Send a prompt from the tool. This page shows when the first request arrives.
              </Text>
            ) : (
              <Waiting state={first.state} onCheckAgain={first.checkAgain} />
            )}
            <Button asChild variant="outline">
              <Link href={APP_ROUTES.modelGateway.logs}>Open logs</Link>
            </Button>
          </Stack>
        </Step>
      </Stack>

      <Collapsible open={manualOpen} onOpenChange={setManualOpen}>
        <Stack gap="comfortable" align="stretch" minWidth="none">
          <Stack align="start">
            <CollapsibleTrigger asChild>
              <Button variant="ghost">
                <Icon name={manualOpen ? 'chevron-down' : 'chevron-right'} size="2xs" />
                Set it up by hand
              </Button>
            </CollapsibleTrigger>
          </Stack>
          <CollapsibleContent>
            <Stack gap="comfortable" minWidth="none">
              {scopes !== null && scopes.length > 0 && (
                <Stack gap="snug" align="start">
                  <Text size="supporting" color="muted">
                    Create a key with <Code>inference:invoke</Code> and <Code>inference:list</Code>,
                    and <Code>inference:anthropic:use</Code> for Claude models.
                  </Text>
                  <Button variant="outline" onClick={() => setCreating(true)}>
                    <Icon name="plus" size="2xs" />
                    Create key
                  </Button>
                </Stack>
              )}
              <SetupManual baseUrl={baseUrl} tool={manualTool} onToolChange={chooseManualTool} />
            </Stack>
          </CollapsibleContent>
        </Stack>
      </Collapsible>

      {creating && (
        <CreateApiKeyWizard
          availableScopes={scopes ?? []}
          scopeOptions={scopeOptions}
          onClose={() => setCreating(false)}
          onCreated={() => {}}
          create={create}
        />
      )}
    </Stack>
  );
}

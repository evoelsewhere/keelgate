'use client';

/**
 * @tier 3 — model-gateway-scoped. Setup in three steps: make a key, point a coding tool at the
 * gateway, then see the first request arrive in Logs.
 */
import { useState, useSyncExternalStore } from 'react';
import Link from 'next/link';
import {
  Button,
  Callout,
  Code,
  CodeBlock,
  Heading,
  Icon,
  Stack,
  StepConnector,
  StepDot,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
  Text,
} from '@keelgate/hades';
import { useBrand } from '@keelgate/theme/brand-provider';
import { deriveSlug } from '@keelgate/lib/slug';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { PageHeader, ScrollRow } from '@keelgate/components';
import type { ScopeOption } from '@keelgate/components';
import type { CreatePATRequest } from '@keelgate/shared/api';
import type { CreatePATResult } from '../_services/tokens-server';
import { GATEWAY_BASE_URL_FALLBACK, gatewayBaseUrlFromWindow } from '../_utils';
import { CreateApiKeyWizard } from './create-api-key-wizard';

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

/** One thing to put in a file: what it does, the block, and the note that belongs to it. */
function Snippet({
  about,
  file,
  code,
  note,
}: {
  about: React.ReactNode;
  file: string;
  code: string;
  note?: React.ReactNode;
}) {
  return (
    <Stack gap="snug" minWidth="none">
      <Text size="supporting" color="muted">
        {about}
      </Text>
      <CodeBlock text={code} filename={file} />
      {note !== undefined && (
        <Callout>
          <Text size="caption">{note}</Text>
        </Callout>
      )}
    </Stack>
  );
}

// ── The tools ─────────────────────────────────────────────────────────────────

function ClaudeCodeGuide({ baseUrl }: { baseUrl: string }) {
  const { productName } = useBrand();
  return (
    <Stack gap="comfortable">
      <Snippet
        about={
          <>
            Send Claude Code to the gateway: add this to your shell profile, under the key from step
            1.
          </>
        }
        file="~/.zshrc"
        code={`export ANTHROPIC_BASE_URL="${baseUrl}"
export ANTHROPIC_AUTH_TOKEN="$KEELGATE_API_KEY"`}
      />
      <Snippet
        about={
          <>
            Name the {productName} model to use for each tier, then run <Code>source ~/.zshrc</Code>
            .
          </>
        }
        file="~/.zshrc"
        code={`export ANTHROPIC_DEFAULT_SONNET_MODEL=anthropic/claude-sonnet-4-6
export ANTHROPIC_DEFAULT_HAIKU_MODEL=anthropic/claude-haiku-4-5
export ANTHROPIC_DEFAULT_OPUS_MODEL=anthropic/claude-opus-4-7
export CLAUDE_CODE_ENABLE_GATEWAY_MODEL_DISCOVERY=1`}
      />
    </Stack>
  );
}

/** A product name with no ASCII letters or digits (東京, &) has an empty slug, which is not a valid config key. */
const FALLBACK_PROVIDER_KEY = 'provider';

function CodexGuide({ baseUrl }: { baseUrl: string }) {
  const { productName } = useBrand();
  const providerKey = deriveSlug(productName) || FALLBACK_PROVIDER_KEY;
  return (
    <Stack gap="comfortable">
      <Snippet
        about={<>Choose {productName} and your default model.</>}
        file="~/.codex/config.toml"
        code={`model_provider = "${providerKey}"
model = "anthropic/claude-sonnet-4-6"`}
      />
      <Snippet
        about={<>Then say what {productName} is, in the same file.</>}
        file="~/.codex/config.toml"
        code={`[model_providers.${providerKey}]
name     = "${productName}"
base_url = "${baseUrl}/v1"
env_key  = "KEELGATE_API_KEY"
wire_api = "responses"`}
        note={
          <>
            <Code>base_url</Code> must end in <Code>/v1</Code>, or every request fails with 403.{' '}
            <Code>env_key</Code> names the variable Codex reads your key from.
          </>
        }
      />
    </Stack>
  );
}

function OpenCodeGuide({ baseUrl }: { baseUrl: string }) {
  const { productName } = useBrand();
  const providerKey = deriveSlug(productName) || FALLBACK_PROVIDER_KEY;
  return (
    <Snippet
      about={<>Add {productName} as a provider, with the models you want to use.</>}
      file="~/.config/opencode/opencode.jsonc"
      code={`{
  "$schema": "https://opencode.ai/config.json",
  "provider": {
    "${providerKey}": {
      "npm": "@ai-sdk/openai-compatible",
      "name": "${productName}",
      "options": {
        "baseURL": "${baseUrl}/v1",
        "apiKey": "{env:KEELGATE_API_KEY}"
      },
      "models": {
        "anthropic/claude-sonnet-4-6": {
          "name": "Claude Sonnet 4.6"
        },
        "anthropic/claude-opus-4-7": {
          "name": "Claude Opus 4.7"
        },
        "anthropic/claude-haiku-4-5": {
          "name": "Claude Haiku 4.5"
        }
      }
    }
  }
}`}
      note={
        <>
          <Code>{'{env:KEELGATE_API_KEY}'}</Code> reads the key from your environment, so you do not
          need <Code>/connect</Code>.
        </>
      }
    />
  );
}

function VSCodeGuide({ baseUrl }: { baseUrl: string }) {
  const { productName } = useBrand();
  return (
    <Stack gap="comfortable">
      <Snippet
        about={
          <>
            VS Code reads the variables of the shell that starts it. Add these, run{' '}
            <Code>source ~/.zshrc</Code>, then start VS Code with <Code>code .</Code>
          </>
        }
        file="~/.zshrc"
        code={`export KEELGATE_API_KEY="keelgate_xxxxxxxx-xxxxxxxx-xxxxxxxx"
export ANTHROPIC_BASE_URL="${baseUrl}"
export ANTHROPIC_AUTH_TOKEN="$KEELGATE_API_KEY"`}
      />
      <Snippet
        about={<>Or set the Claude Code extension in your workspace settings.</>}
        file=".vscode/settings.json"
        code={`{
  "claudeCode.environmentVariables": [
    { "name": "ANTHROPIC_BASE_URL", "value": "${baseUrl}" },
    { "name": "ANTHROPIC_DEFAULT_SONNET_MODEL", "value": "anthropic/claude-sonnet-4-6" },
    { "name": "ANTHROPIC_DEFAULT_HAIKU_MODEL", "value": "anthropic/claude-haiku-4-5" },
    { "name": "ANTHROPIC_DEFAULT_OPUS_MODEL", "value": "anthropic/claude-opus-4-7" },
    { "name": "CLAUDE_CODE_ENABLE_GATEWAY_MODEL_DISCOVERY", "value": "1" }
  ]
}`}
        note={
          <>
            Keep <Code>ANTHROPIC_AUTH_TOKEN</Code> out of this file: it is often committed.
          </>
        }
      />
      <Snippet
        about={
          <>
            Continue, Cline, Roo Code and other extensions that take an OpenAI-compatible endpoint
            can use {productName} directly.
          </>
        }
        file="~/.continue/config.json"
        code={`{
  "models": [
    {
      "title": "${productName}: Claude Sonnet 4.6",
      "provider": "openai",
      "model": "anthropic/claude-sonnet-4-6",
      "apiBase": "${baseUrl}/v1",
      "apiKey": "\${env:KEELGATE_API_KEY}"
    }
  ]
}`}
        note={
          <>
            <Code>apiBase</Code> must end in <Code>/v1</Code>, or every request fails with 403.
          </>
        }
      />
    </Stack>
  );
}

const TOOLS = [
  { value: 'claude-code', label: 'Claude Code', Guide: ClaudeCodeGuide },
  { value: 'codex', label: 'Codex CLI', Guide: CodexGuide },
  { value: 'opencode', label: 'OpenCode', Guide: OpenCodeGuide },
  { value: 'vscode', label: 'VS Code', Guide: VSCodeGuide },
];

// ── SetupTab (exported) ──────────────────────────────────────────────────────

// useSyncExternalStore plumbing for reading the browser host: the host never
// changes, so the store has no subscription. Hydration uses the server
// snapshot (the placeholder), so the snippets match the SSR markup; React then
// re-renders with the real host after mount.
const subscribeNoop = () => () => {};
const getServerBaseUrl = () => GATEWAY_BASE_URL_FALLBACK;

export interface SetupTabProps {
  /** The `?tool=` of the address. */
  initialTool?: string;
  /** What the person can give a key; null when it did not load. */
  scopes: string[] | null;
  scopeOptions?: ScopeOption[];
  /** Makes the key; the page passes the server action, a story a stand-in. */
  create: (request: CreatePATRequest) => Promise<CreatePATResult>;
}

export function SetupTab({ initialTool, scopes, scopeOptions, create }: SetupTabProps) {
  const baseUrl = useSyncExternalStore(subscribeNoop, gatewayBaseUrlFromWindow, getServerBaseUrl);
  const [tool, setTool] = useState(
    TOOLS.some((t) => t.value === initialTool) ? initialTool! : TOOLS[0]!.value,
  );
  const [creating, setCreating] = useState(false);

  // The address keeps the chosen tool, so a link or a reload comes back to it.
  const chooseTool = (value: string) => {
    setTool(value);
    window.history.replaceState(null, '', `?tool=${value}`);
  };

  return (
    <Stack gap="spacious" style={{ maxWidth: '48rem' }}>
      <PageHeader
        title="Set up a tool"
        description="Point your coding tool at the gateway in three steps."
      />

      <Stack gap="none" minWidth="none">
        <Step number={1} title="Create an API key">
          {scopes === null ? (
            <Text size="supporting" color="muted">
              Your permissions did not load, so a key cannot be made here. Reload the page to try
              again.
            </Text>
          ) : scopes.length === 0 ? (
            <Text size="supporting" color="muted">
              You have no permissions to give a key yet. An admin of your tenant can add them.
            </Text>
          ) : (
            <Stack gap="snug" align="start">
              <Text size="supporting" color="muted">
                Give it <Code>inference:invoke</Code> and <Code>inference:list</Code>, and{' '}
                <Code>inference:anthropic:use</Code> for Claude models. Copy the key when it shows:
                it is shown once.
              </Text>
              <Button onClick={() => setCreating(true)}>
                <Icon name="plus" size="2xs" />
                Create key
              </Button>
            </Stack>
          )}
          <Snippet
            about={
              <>
                Put the key in your shell profile, then run <Code>source ~/.zshrc</Code>. Never
                commit it.
              </>
            }
            file="~/.zshrc"
            code={`export KEELGATE_API_KEY="keelgate_xxxxxxxx-xxxxxxxx-xxxxxxxx"`}
          />
        </Step>

        <Step number={2} title="Configure your tool">
          <Tabs value={tool} onValueChange={chooseTool}>
            <ScrollRow>
              <TabsList>
                {TOOLS.map((t) => (
                  <TabsTrigger key={t.value} value={t.value}>
                    {t.label}
                  </TabsTrigger>
                ))}
              </TabsList>
            </ScrollRow>
            {TOOLS.map(({ value, Guide }) => (
              <TabsContent key={value} value={value}>
                <Guide baseUrl={baseUrl} />
              </TabsContent>
            ))}
          </Tabs>
        </Step>

        <Step number={3} title="Check that it works" isLast>
          <Stack gap="snug" align="start">
            <Text size="supporting" color="muted">
              Send a prompt from the tool, then look for it in Logs.
            </Text>
            <Button asChild variant="outline">
              <Link href={APP_ROUTES.modelGateway.logs}>Open logs</Link>
            </Button>
          </Stack>
        </Step>
      </Stack>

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

'use client';

/**
 * @tier 3 — model-gateway-scoped. Setting a tool up by hand: the files to edit, for people who do
 * not want the command, and for VS Code, which has none.
 */
import {
  Callout,
  Code,
  CodeBlock,
  Stack,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
  Text,
} from '@keelgate/hades';
import { brandIcon, ScrollRow } from '@keelgate/components';
import { useBrand } from '@keelgate/theme/brand-provider';
import { deriveSlug } from '@keelgate/lib/slug';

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
export CLAUDE_CODE_ENABLE_GATEWAY_MODEL_DISCOVERY=1
export CLAUDE_CODE_ALWAYS_ENABLE_EFFORT=1`}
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
model = "anthropic/claude-sonnet-4-6"
model_reasoning_effort = "medium"`}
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

/** The lines of a model's `variants`, one for each effort it takes. */
const variants = (levels: string[]) =>
  levels.map((level) => `            "${level}": { "reasoningEffort": "${level}" }`).join(',\n');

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
          "name": "Claude Sonnet 4.6",
          "variants": {
${variants(['low', 'medium', 'high', 'max'])}
          }
        },
        "anthropic/claude-opus-4-7": {
          "name": "Claude Opus 4.7",
          "variants": {
${variants(['low', 'medium', 'high', 'xhigh', 'max'])}
          }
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

function EvoGuide({ baseUrl }: { baseUrl: string }) {
  const { productName } = useBrand();
  const providerKey = deriveSlug(productName) || FALLBACK_PROVIDER_KEY;
  return (
    <Snippet
      about={<>Add {productName} as a provider, with the models you want to use.</>}
      file="~/.evo/agent/models.json"
      code={`{
  "providers": {
    "${providerKey}": {
      "name": "${productName}",
      "baseUrl": "${baseUrl}/v1",
      "api": "openai-completions",
      "apiKey": "$KEELGATE_API_KEY",
      "models": [
        {
          "id": "anthropic/claude-sonnet-4-6",
          "reasoning": true,
          "thinkingLevelMap": { "max": "max" }
        },
        { "id": "anthropic/claude-haiku-4-5" }
      ]
    }
  }
}`}
      note={
        <>
          <Code>$KEELGATE_API_KEY</Code> reads the key from your environment. Start Evo with{' '}
          <Code>{`evo --model ${providerKey}/anthropic/claude-sonnet-4-6`}</Code>.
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
export ANTHROPIC_AUTH_TOKEN="$KEELGATE_API_KEY"
export CLAUDE_CODE_ALWAYS_ENABLE_EFFORT=1`}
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
    { "name": "CLAUDE_CODE_ENABLE_GATEWAY_MODEL_DISCOVERY", "value": "1" },
    { "name": "CLAUDE_CODE_ALWAYS_ENABLE_EFFORT", "value": "1" }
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
  { value: 'evo', label: 'Evo', Guide: EvoGuide },
  { value: 'vscode', label: 'VS Code', Guide: VSCodeGuide },
];

export const isManualTool = (value: string | undefined): value is string =>
  TOOLS.some((t) => t.value === value);

export function SetupManual({
  baseUrl,
  tool,
  onToolChange,
}: {
  baseUrl: string;
  tool: string;
  onToolChange: (tool: string) => void;
}) {
  return (
    <Stack gap="comfortable" minWidth="none">
      <Snippet
        about={
          <>
            Put the key in your shell profile, then run <Code>source ~/.zshrc</Code>. Never commit
            it.
          </>
        }
        file="~/.zshrc"
        code={`export KEELGATE_API_KEY="keelgate_xxxxxxxx-xxxxxxxx-xxxxxxxx"`}
      />
      <Tabs value={tool} onValueChange={onToolChange}>
        <ScrollRow>
          <TabsList>
            {TOOLS.map((t) => {
              const icon = brandIcon(t.value);
              return (
                <TabsTrigger key={t.value} value={t.value} {...(icon && { icon })}>
                  {t.label}
                </TabsTrigger>
              );
            })}
          </TabsList>
        </ScrollRow>
        {TOOLS.map(({ value, Guide }) => (
          <TabsContent key={value} value={value}>
            <Guide baseUrl={baseUrl} />
          </TabsContent>
        ))}
      </Tabs>
    </Stack>
  );
}

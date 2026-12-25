/**
 * What a setup command writes, per tool, before it is turned into a script. Both shells read the
 * same plan, so a setting cannot differ between them.
 */
import { deriveSlug } from '@keelgate/lib/slug';
import type { ReasoningEffort } from '@keelgate/shared/api';

export type CliTool = 'claude-code' | 'codex' | 'opencode' | 'evo';
export type CliSystem = 'posix' | 'windows';

export const TOOL_LABELS: Record<CliTool, string> = {
  'claude-code': 'Claude Code',
  codex: 'Codex CLI',
  opencode: 'OpenCode',
  evo: 'Evo',
};

export interface SetupInput {
  tool: CliTool;
  system: CliSystem;
  /** Where the gateway takes inference requests, e.g. `https://api.example.com`. */
  baseUrl: string;
  key: string;
  /** The id of a virtual model, `family/name`. */
  model: string;
  productName: string;
  /** The effort levels the model takes, lowest first; absent or empty when it takes none. */
  efforts?: ReasoningEffort[];
}

/** The names a command writes. All come from the slug, so none needs quoting in a file. */
export interface SetupPlan {
  tool: CliTool;
  toolLabel: string;
  slug: string;
  productName: string;
  baseUrl: string;
  key: string;
  model: string;
  efforts: ReasoningEffort[];
}

/** A product name with no ASCII letters or digits (東京, &) has an empty slug, which is not a valid config key. */
const FALLBACK_SLUG = 'provider';

/** Each tool has its own variable, so setting up one does not take the key from another. */
export const KEY_VARIABLES = {
  codex: 'KEELGATE_CODEX_KEY',
  opencode: 'KEELGATE_OPENCODE_KEY',
  evo: 'KEELGATE_EVO_KEY',
} as const;

/**
 * A line break in a value could close the quoting around a whole command, and none of these
 * values has a use for one.
 */
const oneLine = (value: string) => value.replace(/[\u0000-\u001f\u007f\u0085\u2028\u2029]+/g, ' ');

export function setupPlan(input: SetupInput): SetupPlan {
  const productName = oneLine(input.productName);
  return {
    tool: input.tool,
    toolLabel: TOOL_LABELS[input.tool],
    slug: deriveSlug(productName) || FALLBACK_SLUG,
    productName,
    baseUrl: oneLine(input.baseUrl).replace(/\/+$/, ''),
    key: oneLine(input.key),
    model: oneLine(input.model),
    efforts: input.efforts ?? [],
  };
}

/** The last line a command prints. Evo's config names no default model, so its line does. */
export function startLine({ tool, toolLabel, slug, model }: SetupPlan): string {
  const line = `Open a new terminal, then start ${toolLabel}`;
  return tool === 'evo' ? `${line}: evo --model ${slug}/${model}` : `${line}.`;
}

export interface Markers {
  begin: string;
  end: string;
}

/** `part` keeps each tool's block apart in a file two of them write, such as a shell profile. */
export function markers(slug: string, part: string): Markers {
  return { begin: `# >>> ${slug} ${part} setup >>>`, end: `# <<< ${slug} ${part} setup <<<` };
}

/** A person's own effort, which the Codex command leaves in place of this line. */
export const CODEX_EFFORT_KEY = 'model_reasoning_effort';
export const CODEX_EFFORT_LINE = `${CODEX_EFFORT_KEY} = "medium"`;

/** Claude Code takes its settings from the environment. */
export function claudeVariables({ baseUrl, key, model, efforts }: SetupPlan): [string, string][] {
  const variables: [string, string][] = [
    ['ANTHROPIC_BASE_URL', baseUrl],
    ['ANTHROPIC_AUTH_TOKEN', key],
    // Every tier gets the chosen model: it is the one the key is allowed to use.
    ['ANTHROPIC_DEFAULT_SONNET_MODEL', model],
    ['ANTHROPIC_DEFAULT_HAIKU_MODEL', model],
    ['ANTHROPIC_DEFAULT_OPUS_MODEL', model],
    ['CLAUDE_CODE_ENABLE_GATEWAY_MODEL_DISCOVERY', '1'],
  ];
  // So that effort is offered whatever the gateway calls the model. Not CLAUDE_CODE_EFFORT_LEVEL,
  // which would lock /effort.
  if (efforts.length > 0) variables.push(['CLAUDE_CODE_ALWAYS_ENABLE_EFFORT', '1']);
  return variables;
}

/** A JSON string is also a TOML basic string. */
const tomlString = (value: string) => JSON.stringify(value);

/** The two parts of `config.toml`: keys that must stand before any table, and the provider's table. */
export function codexConfig({ slug, productName, baseUrl, model, efforts }: SetupPlan) {
  return {
    top: [
      `model_provider = ${tomlString(slug)}`,
      `model = ${tomlString(model)}`,
      // A starting effort, in the middle: the person changes it in Codex or here.
      ...(efforts.includes('medium') ? [CODEX_EFFORT_LINE] : []),
    ],
    table: [
      `[model_providers.${slug}]`,
      `name = ${tomlString(productName)}`,
      // Codex appends /responses to this, so it must end in /v1.
      `base_url = ${tomlString(`${baseUrl}/v1`)}`,
      `env_key = "${KEY_VARIABLES.codex}"`,
      `wire_api = "responses"`,
    ],
  };
}

/** One variant for each level, which OpenCode offers beside the model. */
function openCodeModel(efforts: ReasoningEffort[]) {
  if (efforts.length === 0) return {};
  return {
    variants: Object.fromEntries(efforts.map((level) => [level, { reasoningEffort: level }])),
  };
}

export function openCodeConfig({
  slug,
  productName,
  baseUrl,
  model,
  efforts,
}: SetupPlan): string[] {
  const NAME = '__NAME__';
  const json = JSON.stringify(
    {
      $schema: 'https://opencode.ai/config.json',
      model: `${slug}/${model}`,
      provider: {
        [slug]: {
          npm: '@ai-sdk/openai-compatible',
          name: NAME,
          options: { baseURL: `${baseUrl}/v1`, apiKey: `{env:${KEY_VARIABLES.opencode}}` },
          models: { [model]: openCodeModel(efforts) },
        },
      },
    },
    null,
    2,
  );
  // OpenCode replaces {env:…} and {file:…} anywhere in its config, so the name escapes its braces.
  const name = JSON.stringify(productName).replace(/\{/g, '\\u007b');
  return json.replace(`"${NAME}"`, () => name).split('\n');
}

/** Evo's levels that its models have unless the config says otherwise. */
const EVO_LEVELS = ['minimal', 'low', 'medium', 'high', 'xhigh', 'max'];

/**
 * The whole `models.json` of Evo, between comment lines that mark it as ours. Evo has no setting
 * that names a second file, so a file of the person's own is never written to.
 */
export function evoConfig(plan: SetupPlan): { block: Markers; lines: string[] } {
  const { slug, productName, baseUrl, model, efforts } = plan;
  const block = {
    begin: `// >>> ${slug} evo setup >>>`,
    end: `// <<< ${slug} evo setup <<<`,
  };
  const thinking = {
    reasoning: true,
    // Evo hides xhigh and max unless they are mapped, and offers the others unless they are null.
    thinkingLevelMap: Object.fromEntries(
      EVO_LEVELS.map((level) => [level, (efforts as string[]).includes(level) ? level : null]),
    ),
  };
  const config = {
    providers: {
      [slug]: {
        name: productName,
        baseUrl: `${baseUrl}/v1`,
        api: 'openai-completions',
        apiKey: `$${KEY_VARIABLES.evo}`,
        models: [{ id: model, ...(efforts.length > 0 && thinking) }],
      },
    },
  };
  return { block, lines: JSON.stringify(config, null, 2).split('\n') };
}

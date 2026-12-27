/** @tier 3 — skills/[marketplace]/[...path]-scoped. The skill page in each of its states, at 1440 and 940 wide,
 * loading files and writing bundles through the mocked BFF. */

import { skillUsageResponse } from './skill-usage-story-fixtures';
import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { mockApi, type MockRequest } from '@keelgate/storybook/mock-api';
import {
  BUNDLE_FIXTURES,
  bundleSkills,
  bundlesPage,
} from '../../../../_components/bundle-story-fixtures';
import { BUNDLE_PLUGIN } from '../../../../_components/plugin-story-fixtures';
import {
  MARKETPLACE_FIXTURES,
  pdfFile,
  pdfSkill,
} from '../../../../_components/skills-story-fixtures';
import { NESTED_SKILL, nestedSkillFile } from '../../../../_components/plugin-story-fixtures';
import SkillLoading from '../loading';
import { SkillDetail } from './skill-detail';
import { SkillLoadState } from './skill-load-state';

const FAILING_FILE = 'scripts/fill_fillable_fields.py';

/** The pdf SKILL.md with eight more sections, long enough to clamp at any width. */
const LONG_SKILL_MD = `${pdfSkill().content}
${Array.from(
  { length: 8 },
  (_, i) => `
## Recipe ${i + 1}

Open the source with \`PdfReader\`, change each page, and write the result with \`PdfWriter\`.
`,
).join('')}`;

/** Many bundles, each holding pdf, for the "+N more" state. */
const MANY = Array.from({ length: 10 }, (_, i) => ({
  ...BUNDLE_FIXTURES[2]!,
  slug: `team-${i}`,
  name: `Team ${i + 1} basics`,
}));

const meta: Meta<typeof SkillDetail> = {
  title: 'Pages/Skills and plugins/Detail',
  component: SkillDetail,
  parameters: {
    layout: 'fullscreen',
    nextjs: {
      appDirectory: true,
      navigation: { pathname: '/catalogs/skills/anthropic-skills/skills/pdf' },
    },
    viewport: {
      options: {
        w1440: { name: 'Desktop 1440', styles: { width: '1440px', height: '900px' } },
        w940: { name: 'Laptop 940', styles: { width: '940px', height: '900px' } },
      },
    },
  },
  args: {
    skill: pdfSkill(),
    marketplace: MARKETPLACE_FIXTURES[0],
    marketplaces: MARKETPLACE_FIXTURES,
    bundles: BUNDLE_FIXTURES,
  },
  decorators: [
    bundlesPage({
      'GET /api/agents/runs/skill-usage': skillUsageResponse,
      'GET /api/skills/file': ({ url }: MockRequest) =>
        pdfFile(url.searchParams.get('file') ?? '', [FAILING_FILE]),
      'PUT /api/preferences': {},
    }),
  ],
};
export default meta;
type Story = StoryObj<typeof SkillDetail>;

const at940 = { viewport: { value: 'w940', isRotated: false } };

/** Opens a file in the tree, its folder first. */
async function openFile(canvasElement: HTMLElement, folder: string | null, file: RegExp) {
  const canvas = within(canvasElement);
  if (folder) {
    const row = await canvas.findByRole('treeitem', { name: new RegExp(`^${folder}`) });
    if (row.getAttribute('aria-expanded') === 'false') await userEvent.click(row);
  }
  await userEvent.click(await canvas.findByRole('treeitem', { name: file }));
}

export const Default: Story = {};

/** Imported or uploaded: it leads to its source, and GitHub is not linked. */
export const StoredSource: Story = { args: { stored: { slug: 'acme-tools', name: 'Acme tools' } } };

export const Default940: Story = { globals: at940 };

export const InNoBundle: Story = { args: { bundles: [] } };

/** The route's stand-in while the server reads the skill. */
export const Loading: Story = { render: () => <SkillLoading /> };

export const NotFound: Story = {
  render: () => <SkillLoadState status={404} message="" library="/catalogs" />,
};

export const DidNotLoad: Story = {
  render: () => (
    <SkillLoadState
      status={502}
      message="This marketplace could not be loaded. Try again later."
      library="/catalogs"
    />
  ),
};

export const InManyBundles: Story = { args: { bundles: MANY } };

/** A bundle that holds the whole plugin of the skill brings the skill too. */
export const ThroughPlugin: Story = {
  args: {
    bundles: [
      {
        ...BUNDLE_FIXTURES[0]!,
        plugins: [{ ...BUNDLE_PLUGIN, title: 'Paper kit', skills: bundleSkills(['pdf']) }],
      },
      ...BUNDLE_FIXTURES.slice(1),
    ],
  },
};

/** The picker lists the bundles without the skill; the one declared in git is disabled. */
export const AddToBundleOpen: Story = {
  play: async ({ canvasElement }) => {
    await userEvent.click(
      await within(canvasElement).findByRole('button', { name: 'Add to bundle' }),
    );
  },
};

/** Without skills:bundles:write: no Add to bundle. */
export const ReadOnly: Story = { parameters: { readOnly: true } };

export const BundlesUnavailable: Story = {
  args: { bundles: [], bundlesError: 'Could not load the bundles. Try again.' },
};

export const LongSkill: Story = { args: { skill: pdfSkill({ content: LONG_SKILL_MD }) } };

export const OnlySkillMd: Story = { args: { skill: pdfSkill({ files: [] }) } };

/** Frontmatter, references with a broken one, a file left out and the plugin it belongs to. */
export const WholeSkill: Story = {
  args: { skill: NESTED_SKILL },
  decorators: [
    mockApi({
      'GET /api/skills/file': ({ url }: MockRequest) => ({
        data: nestedSkillFile(url.searchParams.get('file') ?? ''),
      }),
    }),
  ],
};

export const SelectedFile: Story = {
  play: async ({ canvasElement }) => {
    await openFile(canvasElement, 'scripts', /convert_pdf_to_images\.py/);
  },
};

export const SelectedMarkdownFile: Story = {
  play: async ({ canvasElement }) => {
    await openFile(canvasElement, null, /^forms\.md/);
  },
};

export const FileLoading: Story = {
  decorators: [mockApi({ 'GET /api/skills/file': () => new Promise<never>(() => {}) })],
  play: async ({ canvasElement }) => {
    await openFile(canvasElement, null, /^forms\.md/);
  },
};

export const FileFailsToLoad: Story = {
  play: async ({ canvasElement }) => {
    await openFile(canvasElement, 'scripts', /fill_fillable_fields\.py/);
  },
};

/** Opens the Usage tab, with `usage` answering in place of the recorded figures. */
const usageTab = (usage?: () => unknown): Story => ({
  ...(usage && { decorators: [mockApi({ 'GET /api/agents/runs/skill-usage': usage })] }),
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('tab', { name: /Usage/ }));
  },
});

export const UsageLoading = usageTab(() => new Promise<never>(() => {}));

export const UsageFailed = usageTab(() => new Response(null, { status: 500 }));

export const UsageRestricted = usageTab(() => new Response(null, { status: 403 }));

/** A period in which no run had the skill. */
export const UsageEmpty = usageTab(() => ({
  data: {
    total: { attached: 0, used: 0, calls: 0 },
    agents: [],
    bundles: [],
    skills: [],
    single: 0,
    repeats: 0,
    buckets: [],
    runs: [],
    matches: 0,
  },
}));

export const Usage: Story = {
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('tab', { name: /Usage/ }));
  },
};

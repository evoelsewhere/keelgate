// The pictures of the console on the landing page. They are stories of the console's Storybook, so every name and number
// in them is invented. With Storybook running (`pnpm storybook` in frontend), run
//   node scripts/console-shots.mjs [address] [name ...]
// and look at src/assets/console before you commit: a story can change.
import { mkdirSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { chromium } from 'playwright-core';
import sharp from 'sharp';

const SHOTS = [
  { name: 'dashboard', story: 'pages-dashboard--default' },
  { name: 'factory', story: 'pages-factories-detail--follow-ticket' },
  { name: 'run', story: 'pages-agents-run--activity' },
  { name: 'tickets', story: 'pages-tickets--default' },
  { name: 'events', story: 'pages-events--default' },
  // Parts of a page, large enough to read beside a text.
  { name: 'budgets', story: 'pages-models-budgets--default', clip: { x: 240, y: 60, width: 1190, height: 840 } },
  { name: 'evals', story: 'pages-agents-detail-evals--worse', clip: { x: 240, y: 212, width: 1190, height: 688 } },
  { name: 'software', story: 'pages-environments--create-wizard-software', element: '[role="dialog"]' },
  { name: 'import', story: 'pages-factories-import--preview', element: '[role="dialog"]' },
  { name: 'evaluate', story: 'pages-policy-evaluate--denied', clip: { x: 240, y: 60, width: 1190, height: 620 } },
];

const [address = 'http://localhost:6006', ...names] = process.argv.slice(2);
const out = fileURLToPath(new URL('../src/assets/console/', import.meta.url));
mkdirSync(out, { recursive: true });
const browser = await chromium.launch({ channel: 'chrome' });
const jobs = SHOTS.filter((s) => !names.length || names.includes(s.name)).flatMap((s) => ['light', 'dark'].map((t) => [s, t]));
const work = async () => {
  for (let job; (job = jobs.shift()); ) {
    const [{ name, story, clip, element }, theme] = job;
    const context = await browser.newContext({
      viewport: { width: 1440, height: 900 },
      deviceScaleFactor: 2,
      colorScheme: theme,
      reducedMotion: 'reduce',
    });
    const page = await context.newPage();
    await page.goto(`${address}/iframe.html?id=${story}&viewMode=story&globals=theme:${theme}`, { timeout: 60_000 });
    await page.waitForFunction(() => document.querySelector('#storybook-root')?.innerText.length > 40, null, { timeout: 45_000 });
    await page.waitForTimeout(2000);
    const picture = element ? await page.locator(element).first().screenshot() : await page.screenshot({ clip });
    await sharp(picture).webp({ quality: 86 }).toFile(`${out}${name}-${theme}.webp`);
    await context.close();
  }
};
await Promise.all([work(), work(), work(), work()]);
await browser.close();

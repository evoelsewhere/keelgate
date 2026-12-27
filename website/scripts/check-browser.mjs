// Opens every page of dist in Chrome, at the four sizes and in both themes: nothing scrolls sideways, axe finds no fault
// (contrast, names, roles, order of headings), the console has no error, and the parts that react work with the keyboard.
// `pnpm check:browser [page ...]`
import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { availableParallelism } from 'node:os';
import path from 'node:path';
import { chromium } from 'playwright-core';
import { DIST, serve } from './serve.mjs';

const axe = readFileSync(createRequire(import.meta.url).resolve('axe-core/axe.min.js'), 'utf8');
const asked = process.argv.slice(2);
const sitemap = readFileSync(path.join(DIST, 'sitemap-0.xml'), 'utf8');
const pages = asked.length ? asked : [...sitemap.matchAll(/<loc>([^<]+)<\/loc>/g)].map((m) => new URL(m[1]).pathname).concat('/no-such-page/');
const SIZES = [
  [375, 812],
  [768, 1024],
  [1280, 800],
  [1920, 1080],
];

const site = await serve();
const browser = await chromium.launch({ channel: 'chrome' });
const problems = new Set();
let looked = 0;

// Each page is loaded once for a theme, and then takes the four sizes.
const jobs = pages.flatMap((at) => ['light', 'dark'].map((theme) => ({ at, theme })));
const work = async () => {
  const context = await browser.newContext({ reducedMotion: 'reduce' });
  const tab = await context.newPage();
  let at = '';
  tab.on('pageerror', (e) => problems.add(`${at}: ${e.message}`));
  tab.on('console', (m) => {
    if (m.type() === 'error' && !(at === '/no-such-page/' && m.text().includes('404'))) problems.add(`${at}: ${m.text()}`);
  });
  for (let job; (job = jobs.shift()); ) {
    const { theme } = job;
    at = job.at;
    await tab.emulateMedia({ colorScheme: theme });
    await tab.setViewportSize({ width: SIZES[0][0], height: SIZES[0][1] });
    await tab.goto(site.url + at, { waitUntil: 'load' });
    await tab.evaluate(() => document.fonts.ready);
    await tab.evaluate(axe);
    for (const [width, height] of SIZES) {
      await tab.setViewportSize({ width, height });
      // Two frames: one for the layout, one for what listens to the size.
      await tab.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))));
      const wide = await tab.evaluate(() => {
        const over = document.documentElement.scrollWidth - innerWidth;
        if (over <= 0) return null;
        const out = [...document.querySelectorAll('body *')].filter((e) => e.getBoundingClientRect().right > innerWidth + 1);
        return `${over}px, ${out.slice(0, 3).map((e) => `${e.tagName.toLowerCase()}.${e.className}`).join(' ')}`;
      });
      if (wide) problems.add(`${at} at ${width}: scrolls sideways by ${wide}`);
      const faults = await tab.evaluate(async () =>
        (await axe.run(document, { runOnly: ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa', 'best-practice'] })).violations.flatMap((v) =>
          v.nodes
            // Starlight's search button shows its shortcut, which WCAG 2.5.3 does not count to the label.
            .filter((n) => !(v.id === 'label-content-name-mismatch' && n.target[0].startsWith('button[data-open-modal')))
            .slice(0, 3)
            .map((n) => `${v.id}: ${n.target.join(' ')} ${n.any[0]?.message ?? n.all[0]?.message ?? ''}`),
        ),
      );
      for (const f of faults) problems.add(`${at} in ${theme} at ${width}: ${f}`);
      looked += 1;
    }
  }
  await context.close();
};
await Promise.all(Array.from({ length: Math.min(4, availableParallelism()) }, work));

// ── What reacts, by keyboard alone ───────────────────────────────────────────────────────────────────────────────────
const reacts = async () => {
  const expect = (ok, what) => ok || problems.add(`keyboard: ${what}`);
  const context = await browser.newContext({ viewport: { width: 1280, height: 800 }, colorScheme: 'light' });
  const tab = await context.newPage();
  await tab.goto(site.url, { waitUntil: 'load' });
  await tab.keyboard.press('Tab');
  expect(await tab.evaluate(() => document.activeElement.classList.contains('skip')), 'the first stop is not the link to the content');

  await tab.waitForTimeout(3500);
  const says = () => tab.textContent('.says');
  const before = await says();
  await tab.waitForTimeout(3000);
  expect((await says()) !== before, 'the line does not move by itself');
  await tab.focus('.play');
  await tab.keyboard.press('Enter');
  const held = await says();
  await tab.waitForTimeout(3000);
  expect((await says()) === held && (await tab.textContent('.play span')) === 'Play', 'Pause does not stop the line');

  await tab.focus('[role=tab][aria-selected=true]');
  await tab.keyboard.press('ArrowRight');
  expect(await tab.isVisible('#page-factory'), 'the arrow does not choose the next page of the console');
  expect(!(await tab.isVisible('#page-dashboard')), 'the first page of the console stays');

  await tab.focus('theme-toggle button');
  await tab.keyboard.press('Space');
  const theme = () => tab.evaluate(() => document.documentElement.dataset.theme);
  expect((await theme()) === 'dark', 'the theme does not change');
  await tab.goto(`${site.url}/docs/`, { waitUntil: 'load' });
  expect((await theme()) === 'dark', 'the documentation forgets the theme');

  await tab.waitForSelector('button[data-open-modal]:enabled');
  await tab.focus('button[data-open-modal]');
  await tab.keyboard.press('Enter');
  await tab.waitForSelector('dialog[open] input', { timeout: 20_000 });
  await tab.keyboard.type('backup', { delay: 30 });
  await tab.waitForSelector('dialog[open] a[href*="/docs/operate/backup/"]', { timeout: 10_000 }).catch(() => problems.add('search: "backup" does not find its page'));

  const still = await browser.newContext({ viewport: { width: 1280, height: 800 }, reducedMotion: 'reduce' });
  const quiet = await still.newPage();
  await quiet.goto(site.url, { waitUntil: 'load' });
  await quiet.waitForTimeout(2500);
  expect((await quiet.textContent('.play span')) === 'Play', 'the line moves for someone who asked for less motion');
};
if (!asked.length || asked.includes('/')) await reacts().catch((e) => problems.add(`keyboard: ${e.message.split('\n')[0]}`));

await browser.close();
site.close();
for (const p of problems) console.log(`✗ ${p}`);
console.log(`${pages.length} pages, looked at ${looked} times, ${problems.size} problems`);
process.exitCode = problems.size ? 1 : 0;

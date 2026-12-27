// Pictures of pages of dist, in Chrome: `pnpm screens [page ...]` writes .shots/<page>-<width>-<theme>.png.
// --view takes the first screen only, --widths=375,1280 and --themes=dark choose.
import { mkdirSync } from 'node:fs';
import { chromium } from 'playwright-core';
import { serve } from './serve.mjs';

const args = process.argv.slice(2);
const option = (name, fallback) => args.find((a) => a.startsWith(`--${name}=`))?.split('=')[1].split(',') ?? fallback;
const pages = args.filter((a) => !a.startsWith('--'));
const widths = option('widths', ['375', '768', '1280', '1920']).map(Number);
const themes = option('themes', ['light', 'dark']);
const HEIGHTS = { 375: 812, 768: 1024, 1280: 800, 1920: 1080 };

const out = new URL('../.shots/', import.meta.url).pathname.replaceAll('%20', ' ');
mkdirSync(out, { recursive: true });
const site = await serve();
const browser = await chromium.launch({ channel: 'chrome' });
const jobs = (pages.length ? pages : ['/']).flatMap((p) => widths.flatMap((w) => themes.map((t) => [p, w, t])));
const work = async () => {
  for (let job; (job = jobs.shift()); ) {
    const [page, width, theme] = job;
    const context = await browser.newContext({
      viewport: { width, height: HEIGHTS[width] ?? 800 },
      colorScheme: theme,
      reducedMotion: 'reduce',
    });
    const tab = await context.newPage();
    await tab.goto(site.url + page, { waitUntil: 'load' });
    const full = !args.includes('--view');
    if (full) {
      // Pictures load when they come near.
      await tab.evaluate(async () => {
        for (let y = 0; y < document.body.scrollHeight; y += 600) {
          scrollTo(0, y);
          await new Promise((r) => setTimeout(r, 40));
        }
        scrollTo(0, 0);
      });
    }
    await tab.waitForTimeout(250);
    const name = page.replace(/^\/|\/$/g, '').replaceAll('/', '_') || 'home';
    await tab.screenshot({ path: `${out}${name}-${width}-${theme}.png`, fullPage: full });
    await context.close();
  }
};
await Promise.all([work(), work(), work(), work()]);
await browser.close();
site.close();

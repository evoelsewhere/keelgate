// Draws public/social.png, the picture that a link to the site shows: `node scripts/social.mjs`.
import { readFileSync } from 'node:fs';
import { chromium } from 'playwright-core';

const at = (p) => new URL(p, import.meta.url);
const font = readFileSync(at('../node_modules/@fontsource-variable/geist/files/geist-latin-wght-normal.woff2')).toString('base64');
const stills = JSON.parse(readFileSync(at('../src/data/avatars.json'), 'utf8'));
const agent = (shape, color) => {
  const s = stills[shape];
  const parts = s.parts.map(({ m, d, eye }) =>
    eye
      ? `<rect transform="${m}" x="${eye[0]}" y="${eye[1]}" width="${eye[2]}" height="${eye[3]}" rx="${eye[4]}" fill="#171717"/>`
      : `<path transform="${m}" d="${d}"/>`,
  );
  return `<svg viewBox="0 0 100 100" width="104" height="104"><g transform="${s.root}" fill="${color}">${parts.join('')}</g></svg>`;
};
const line = [
  ['lightbulb', '#9ea4ff', '#5fc4b4'],
  ['controller', '#73b1ff', '#8fa8ff'],
  ['mug', '#c598e7', '#d78ad0'],
  ['watering-can', '#62c0ba', '#5fc4b4'],
  ['sprout', '#54bce2', '#8fa8ff'],
  ['chat', '#a4afbe', '#8fa8ff'],
];
const page = `<!doctype html><style>
@font-face{font-family:Geist;src:url(data:font/woff2;base64,${font});font-weight:100 900}
*{box-sizing:border-box;margin:0}
body{width:1200px;height:630px;padding:64px 72px 0;background:#090a0d;color:#ebedf1;font-family:Geist;position:relative;overflow:hidden}
.name{display:flex;align-items:center;gap:16px;font-size:40px;font-weight:600;letter-spacing:-.03em}
h1{margin-top:46px;font-size:112px;font-weight:600;line-height:.98;letter-spacing:-.05em}
.line{position:absolute;left:0;right:0;bottom:76px;display:flex;justify-content:space-between;padding:0 72px}
.line::after{content:'';position:absolute;left:0;right:0;bottom:3px;height:4px;background:#585c64;z-index:-1}
.line div{width:128px;display:grid;justify-items:center;border-bottom:10px solid var(--k);border-radius:0 0 6px 6px}
svg{display:block}
</style><div class="name"><svg width="42" height="47" viewBox="-244 -274 488 546" fill="none" stroke-linecap="round"><path d="M-200 195V-30A200 200 0 0 1 200 -30V195" stroke="#ebedf1" stroke-width="88"/><path d="M-64 240V-10A64 64 0 0 1 64 -10V240" stroke="#3c77f5" stroke-width="64"/></svg>keelgate</div>
<h1>Run your own<br>agent factory</h1>
<div class="line">${line.map(([s, c, k]) => `<div style="--k:${k}">${agent(s, c)}</div>`).join('')}</div>`;

const browser = await chromium.launch({ channel: 'chrome' });
const tab = await browser.newPage({ viewport: { width: 1200, height: 630 } });
await tab.setContent(page);
await tab.evaluate(() => document.fonts.ready);
await tab.screenshot({ path: at('../public/social.png').pathname.replaceAll('%20', ' ') });
await browser.close();

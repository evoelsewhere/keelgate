// Checks dist after a build, without a browser: links and their #parts, metadata, the colours, the words that the
// repository does not use, and the make targets that the documentation names. `pnpm check`, or `pnpm check --with-demo`
// for a build that is to be published, where /demo must be there when a page links to it.
import { existsSync, readFileSync, readdirSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { SITE } from '../src/site.mjs';
import { DIST, fileOf } from './serve.mjs';

const root = fileURLToPath(new URL('../', import.meta.url));
const withDemo = process.argv.includes('--with-demo');
const problems = [];
const files = (dir, end) =>
  readdirSync(dir, { recursive: true, withFileTypes: true })
    .filter((e) => e.isFile() && e.name.endsWith(end))
    .map((e) => path.join(e.parentPath, e.name));

if (!existsSync(DIST)) {
  console.error('dist is missing. Run: pnpm build');
  process.exit(1);
}

// ── Pages ────────────────────────────────────────────────────────────────────────────────────────────────────────────
const demo = path.join(DIST, 'demo') + path.sep;
const pages = files(DIST, '.html').filter((f) => !f.startsWith(demo));
const read = new Map();
const html = (file) => read.get(file) ?? read.set(file, readFileSync(file, 'utf8')).get(file);
const outside = new Set();
let links = 0;

for (const page of pages) {
  const at = `/${path.relative(DIST, page).replace(/index\.html$/, '')}`;
  const text = html(page);
  const say = (what) => problems.push(`${at}: ${what}`);

  for (const [what, pattern] of [
    ['a title', /<title>[^<]{5,}<\/title>/],
    ['a description', /<meta name="description" content="[^"]{20,}"/],
    ['a social picture', /<meta property="og:image" content="https:\/\/[^"]+"/],
    ['a language', /<html[^>]* lang="en"/],
  ])
    if (!pattern.test(text)) say(`lacks ${what}`);
  const headings = text.match(/<h1[\s>]/g)?.length ?? 0;
  if (headings !== 1) say(`has ${headings} h1`);
  for (const [img] of text.matchAll(/<img\b[^>]*>/g)) if (!/\balt=/.test(img)) say(`a picture has no alt: ${img.slice(0, 90)}`);

  for (const [, raw] of text.matchAll(/\s(?:href|src)="([^"]*)"/g)) {
    const link = raw.replaceAll('&amp;', '&');
    if (/^(mailto:|data:|javascript:)/.test(link)) continue;
    const url = new URL(link, SITE + at);
    if (url.origin !== SITE) {
      outside.add(url.origin + url.pathname);
      continue;
    }
    links += 1;
    if (url.pathname.startsWith('/demo/') && !withDemo) continue;
    const target = fileOf(url.pathname);
    if (!target) say(`leads to ${url.pathname}, which does not exist`);
    else if (!path.extname(url.pathname) && !url.pathname.endsWith('/')) say(`${url.pathname} lacks the slash at its end`);
    else if (url.hash && target.endsWith('.html') && !html(target).includes(`id="${decodeURIComponent(url.hash.slice(1))}"`))
      say(`leads to ${url.pathname}${url.hash}, which has no such part`);
  }
}
for (const needed of ['index.html', '404.html', 'docs/index.html', 'sitemap-index.xml', 'robots.txt', 'social.png'])
  if (!existsSync(path.join(DIST, needed))) problems.push(`dist lacks ${needed}`);
// A build that links to no demo needs none.
if (withDemo && !process.env.WITHOUT_DEMO && !existsSync(path.join(DIST, 'demo/index.html'))) problems.push('dist lacks demo/index.html. Run: pnpm add-demo <folder>');

// ── The colours are those of the console ─────────────────────────────────────────────────────────────────────────────
const block = (css, start) => {
  const out = {};
  let inside = false;
  for (const line of css.replace(/\/\*[\s\S]*?\*\//g, '').split('\n')) {
    if (/^\S.*\{/.test(line)) inside = start.test(line);
    const m = inside && line.match(/^\s*(--hades-raw-[\w-]+):\s*(#[0-9a-f]+);/);
    if (m) out[m[1]] = m[2];
  }
  return out;
};
const ours = readFileSync(path.join(root, 'src/styles/tokens.css'), 'utf8');
const theirs = readFileSync(path.join(root, '../frontend/src/packages/hades/src/tokens/tokens.css'), 'utf8');
for (const [theme, own, console_] of [
  ['dark', /^:root \{/, /^:root \{/],
  ['light', /^:root\[data-theme='light'\] \{/, /^\[data-theme='light'\] \{/],
]) {
  const want = block(theirs, console_);
  for (const [name, value] of Object.entries(block(ours, own)))
    if (want[name] !== value) problems.push(`tokens.css, ${theme}: ${name} is ${value} here and ${want[name]} in the console`);
}

// ── The words ────────────────────────────────────────────────────────────────────────────────────────────────────────
const targets = new Set(readFileSync(path.join(root, '../Makefile'), 'utf8').match(/^[a-z][\w-]*(?=:)/gm));
// deploy/compose has a Makefile of its own with two of the names.
for (const file of [...files(path.join(root, 'src'), '.mdx'), ...files(path.join(root, 'src'), '.astro'), ...files(path.join(root, 'src'), '.ts')]) {
  const text = readFileSync(file, 'utf8');
  const name = path.relative(root, file);
  if (text.replace(/replaceAll\([^)]*\)/g, '').includes('—')) problems.push(`${name}: an em dash. Use a comma, a full stop or a colon`);
  if (/coming soon|not yet (built|implemented)/i.test(text)) problems.push(`${name}: speaks of what is not there`);
  if (file.endsWith('.mdx'))
    for (const [, target] of text.matchAll(/(?:^\s*|`)make ([a-z][\w-]*)/gm))
      if (!targets.has(target)) problems.push(`${name}: "make ${target}" is no target of the Makefile`);
}

// ── Addresses outside, only when asked, since they need the network ──────────────────────────────────────────────────
if (process.argv.includes('--outside')) {
  const list = [...outside].filter((u) => !/example\.com|^http:\/\/127/.test(u));
  await Promise.all(
    list.map(async (url) => {
      try {
        const res = await fetch(url, { method: 'GET', redirect: 'follow', signal: AbortSignal.timeout(20_000) });
        await res.body?.cancel();
        if (res.status === 404 || res.status === 410) problems.push(`${url} answers ${res.status}`);
      } catch (e) {
        problems.push(`${url} does not answer: ${e.cause?.code ?? e.message}`);
      }
    }),
  );
  console.log(`${list.length} addresses outside looked up`);
}

for (const p of problems) console.log(`✗ ${p}`);
console.log(`${pages.length} pages, ${links} links inside the site, ${problems.length} problems`);
process.exitCode = problems.length ? 1 : 0;

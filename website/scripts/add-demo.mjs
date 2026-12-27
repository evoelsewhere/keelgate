// Puts the demo of the console into the finished site, at /demo: `pnpm add-demo`, after `pnpm build`.
//
//   pnpm add-demo            builds the demo as demo.json says, and copies it
//   pnpm add-demo <folder>   copies a demo that is built already
//
// demo.json, which belongs to the demo, holds the command that builds it from the root of the repository, and the folder
// that it writes: {"build": "...", "folder": "..."}.
import { execSync } from 'node:child_process';
import { cpSync, existsSync, readFileSync, readdirSync, rmSync, statSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { DIST } from './serve.mjs';

const fail = (why) => {
  console.error(why);
  process.exit(1);
};
const root = fileURLToPath(new URL('../../', import.meta.url));
const settings = fileURLToPath(new URL('../demo.json', import.meta.url));

if (!existsSync(path.join(DIST, 'index.html'))) fail('Build the site first: pnpm build');
let folder = process.argv[2] && path.resolve(process.argv[2]);
if (!folder) {
  if (!existsSync(settings)) fail('website/demo.json is missing, so there is no demo to build. WITHOUT_DEMO=1 pnpm build makes a site that links to none.');
  const demo = JSON.parse(readFileSync(settings, 'utf8'));
  execSync(demo.build, { cwd: root, stdio: 'inherit' });
  folder = path.join(root, demo.folder);
}

const index = path.join(folder, 'index.html');
if (!existsSync(index)) fail(`${folder} has no index.html`);
// The demo is served below /demo. An address that begins at the root would reach the site instead.
const astray = [...readFileSync(index, 'utf8').matchAll(/\s(?:src|href)="(\/(?!\/|demo\/|docs\/|")[^"]*)"/g)].map((m) => m[1]);
if (astray.length) fail(`index.html of the demo asks for ${astray.slice(0, 3).join(', ')}. Build it for the path /demo.`);

const to = path.join(DIST, 'demo');
rmSync(to, { recursive: true, force: true });
cpSync(folder, to, { recursive: true });
const files = readdirSync(to, { recursive: true }).map((f) => path.join(to, f)).filter((f) => statSync(f).isFile());
const size = files.reduce((sum, f) => sum + statSync(f).size, 0);
console.log(`The demo is at /demo: ${files.length} files, ${(size / 1e6).toFixed(1)} MB`);

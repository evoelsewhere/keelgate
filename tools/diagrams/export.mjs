// Exports every docs/diagrams/*.html (a diagram-design page) to a sibling *.svg:
// the page's <svg> with its text outlined in Geist, stamped with the page's
// sha256 so check.mjs can tell a stale export without a browser. No browser and
// no network are needed: `node export.mjs`.
import fs from "node:fs";
import path from "node:path";
import crypto from "node:crypto";
import { fileURLToPath } from "node:url";
import { outlineText } from "./outline.mjs";

const dir = path.dirname(fileURLToPath(import.meta.url));
const diagramsDir = path.resolve(dir, "../../docs/diagrams");

export const STAMP = "diagram-sha256";
// Line endings are left out: a checkout may have CRLF where the commit has LF.
export const sourceHash = (buf) => crypto.createHash("sha256").update(buf.toString("utf8").replaceAll("\r\n", "\n")).digest("hex");

export function sources() {
  if (!fs.existsSync(diagramsDir)) return [];
  return fs
    .readdirSync(diagramsDir)
    .filter((f) => f.endsWith(".html"))
    .map((f) => path.join(diagramsDir, f));
}

// The diagram is the one <svg> in the page; the page around it is not exported.
export function extractSvg(html, name) {
  const m = html.match(/<svg\b[\s\S]*?<\/svg>/);
  if (!m) throw new Error(`${name}: no <svg> found`);
  return m[0].replace(/^[ \t]+/gm, "");
}

function main() {
  const files = sources();
  if (files.length === 0) {
    console.log("no .html sources under docs/diagrams");
    return;
  }
  for (const src of files) {
    const raw = fs.readFileSync(src);
    const svg = extractSvg(raw.toString("utf8"), path.basename(src));
    const out = outlineText(svg);
    const outPath = src.replace(/\.html$/, ".svg");
    fs.writeFileSync(outPath, `<!-- ${STAMP}: ${sourceHash(raw)} -->\n${out}\n`);
    console.log(`rendered ${path.basename(outPath)}`);
  }
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) main();

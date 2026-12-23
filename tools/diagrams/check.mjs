// Sync check: every docs/diagrams/*.html must have a sibling .svg stamped with
// the current page sha256. Pure fs + crypto, no browser, safe for `make check`.
// A stale or missing SVG fails with the pages that need `make diagrams`.
import fs from "node:fs";
import path from "node:path";
import crypto from "node:crypto";
import { fileURLToPath } from "node:url";

const dir = path.dirname(fileURLToPath(import.meta.url));
const diagramsDir = path.resolve(dir, "../../docs/diagrams");
const STAMP = "diagram-sha256";
// As sourceHash in export.mjs, which needs a browser package to import.
const hash = (buf) => crypto.createHash("sha256").update(buf.toString("utf8").replaceAll("\r\n", "\n")).digest("hex");

if (!fs.existsSync(diagramsDir)) process.exit(0);

const stale = [];
for (const f of fs.readdirSync(diagramsDir)) {
  if (!f.endsWith(".html")) continue;
  const src = path.join(diagramsDir, f);
  const svg = src.replace(/\.html$/, ".svg");
  if (!fs.existsSync(svg)) {
    stale.push(`${f} -> missing ${path.basename(svg)}`);
    continue;
  }
  const want = hash(fs.readFileSync(src));
  // Anchored to the comment export.mjs writes, so diagram text cannot spoof it.
  const m = fs
    .readFileSync(svg, "utf8")
    .match(new RegExp(`^<!-- ${STAMP}: ([0-9a-f]{64}) -->$`, "m"));
  if (!m) stale.push(`${path.basename(svg)} -> no ${STAMP} stamp`);
  else if (m[1] !== want) stale.push(`${path.basename(svg)} -> stale (page changed)`);
}

if (stale.length > 0) {
  console.error("Diagram SVGs out of sync with their pages:");
  for (const s of stale) console.error(`  ${s}`);
  console.error("Run: make diagrams");
  process.exit(1);
}
console.log("diagrams in sync");

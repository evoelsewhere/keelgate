// Replaces every <text> in a diagram's SVG with outlined Geist glyphs, so the
// committed SVG renders the same on GitHub, in docs and in a browser with no font
// installed. It reads what each <text> already declares: family (Geist or Geist
// Mono), size, weight, tracking in em, anchor and fill. Geist's Latin subset has
// no arrow glyph, so "→" is drawn as a stroked arrow.
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import opentype from "opentype.js";

const dir = path.dirname(fileURLToPath(import.meta.url));
const cache = new Map();
const WEIGHTS = [400, 500, 600];

function font(pkg, weight) {
  const w = WEIGHTS.reduce((a, b) => (Math.abs(b - weight) < Math.abs(a - weight) ? b : a));
  const key = `${pkg}-${w}`;
  if (!cache.has(key)) {
    const file = path.join(dir, "node_modules/@fontsource", pkg, "files", `${pkg}-latin-${w}-normal.woff`);
    const buf = fs.readFileSync(file);
    cache.set(key, opentype.parse(buf.buffer.slice(buf.byteOffset, buf.byteOffset + buf.byteLength)));
  }
  return cache.get(key);
}

const unescapeXml = (s) =>
  s.replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&quot;/g, '"').replace(/&#39;/g, "'").replace(/&amp;/g, "&");
const escapeXml = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
const attr = (tag, name) => (tag.match(new RegExp(`\\s${name}="([^"]*)"`)) || [])[1];
const PATH = { decimalPlaces: 1, optimize: false, flipY: false };

function outline(tag, body) {
  const text = unescapeXml(body);
  const size = parseFloat(attr(tag, "font-size"));
  const x = parseFloat(attr(tag, "x"));
  const y = parseFloat(attr(tag, "y"));
  const fill = attr(tag, "fill") || "#171717";
  const anchor = attr(tag, "text-anchor") || "start";
  const weight = parseInt(attr(tag, "font-weight") || "400", 10);
  const tracking = parseFloat(attr(tag, "letter-spacing") || "0") || 0; // em
  const family = attr(tag, "font-family") || "";
  const mono = /Geist Mono/i.test(family);
  const f = font(mono ? "geist-mono" : "geist-sans", weight);
  const opts = { kerning: true, letterSpacing: tracking, features: { liga: false, rlig: false, calt: false, clig: false } };

  const parts = text.split("→");
  const ARROW = 0.95 * size;
  const widths = parts.map((p) => (p ? f.getAdvanceWidth(p, size, opts) : 0));
  const total = widths.reduce((a, b) => a + b, 0) + (parts.length - 1) * ARROW;
  let cx = anchor === "middle" ? x - total / 2 : anchor === "end" ? x - total : x;
  let d = "";
  const strokes = [];
  parts.forEach((p, i) => {
    if (p) d += f.getPath(p, cx, y, size, opts).toPathData(PATH);
    cx += widths[i];
    if (i < parts.length - 1) {
      const mid = y - 0.3 * size;
      const x1 = cx + 0.12 * size;
      const x2 = cx + ARROW - 0.12 * size;
      const h = 0.2 * size;
      strokes.push(`M${x1.toFixed(1)} ${mid.toFixed(1)}H${x2.toFixed(1)}M${(x2 - h).toFixed(1)} ${(mid - h).toFixed(1)}L${x2.toFixed(1)} ${mid.toFixed(1)}L${(x2 - h).toFixed(1)} ${(mid + h).toFixed(1)}`);
      cx += ARROW;
    }
  });
  const arrows = strokes.length
    ? `<path fill="none" stroke="${fill}" stroke-width="${(0.075 * size).toFixed(2)}" stroke-linecap="round" stroke-linejoin="round" d="${strokes.join("")}"></path>`
    : "";
  return `<g><path fill="${fill}" d="${d}"></path>${arrows}<title>${escapeXml(text)}</title></g>`;
}

export function outlineText(svg) {
  return svg.replace(/<text\b([^>]*)>([^<]*)<\/text>/g, (_, tag, body) => outline(tag, body));
}

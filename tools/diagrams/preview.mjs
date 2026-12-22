// Renders a diagram to a PNG at natural size for visual self-review while
// drafting. Accepts a docs/diagrams page (.html, its <svg> is used) or an
// exported .svg. A review aid, not part of `make check`.
//
//   node tools/diagrams/preview.mjs <input.html|input.svg> [out.png]
//
// Screenshots the <svg> element at its intrinsic size (deviceScaleFactor 2), so
// the PNG matches how the SVG renders on GitHub with no aspect distortion.
import fs from "node:fs";
import { chromium } from "@playwright/test";

async function main() {
  const input = process.argv[2];
  if (!input || !fs.existsSync(input)) {
    console.error("usage: node preview.mjs <input.html|input.svg> [out.png]");
    process.exit(1);
  }
  const out = process.argv[3] || input.replace(/\.(html|svg)$/, ".preview.png");
  let svg = fs.readFileSync(input, "utf8");
  if (input.endsWith(".html")) svg = svg.match(/<svg\b[\s\S]*?<\/svg>/)[0];
  const browser = await chromium.launch();
  try {
    const page = await browser.newPage({ deviceScaleFactor: 2 });
    await page.setContent(`<!doctype html><html><body style="margin:0">${svg}</body></html>`);
    const el = await page.$("svg");
    const [vw, vh] = await el.evaluate((s) => [s.viewBox.baseVal.width, s.viewBox.baseVal.height]);
    const vb = { width: vw, height: vh };
    await page.setViewportSize({ width: Math.ceil(vb.width), height: Math.ceil(vb.height) });
    await el.evaluate((s, vb) => {
      s.setAttribute("width", vb.width);
      s.setAttribute("height", vb.height);
      s.style.minWidth = "0";
    }, vb);
    await el.screenshot({ path: out });
    console.log(`preview ${out}`);
  } finally {
    await browser.close();
  }
}

main().catch((e) => {
  console.error(e.message || e);
  process.exit(1);
});

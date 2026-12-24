// Draws the README's diagram in the light and the dark theme:
//   node tools/diagrams/readme.mjs
// writes .github/assets/how-it-works-{light,dark}.svg. Text is outlined, so both render the same on GitHub.
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { outlineText } from "./outline.mjs";

const out = path.join(path.dirname(fileURLToPath(import.meta.url)), "../../.github/assets");

const THEMES = {
  light: { paper: "#FAFAFA", edge: "#E5E5E5", zone: "#F2F2F2", zoneEdge: "#DCDCDC", node: "#FFFFFF", nodeEdge: "#C9C9C9", ink: "#171717", muted: "#4D4D4D", line: "#666666", accent: "#006CE8", tint: "#EAF3FF" },
  dark: { paper: "#0A0A0A", edge: "#262626", zone: "#131313", zoneEdge: "#2B2B2B", node: "#1C1C1C", nodeEdge: "#454545", ink: "#EDEDED", muted: "#A1A1A1", line: "#8A8A8A", accent: "#3291FF", tint: "#0E2340" },
};

const W = 1128;
const H = 468;

function draw(c) {
  const text = (x, y, s, { size = 12, weight = 400, fill = c.muted, anchor = "middle" } = {}) =>
    `<text x="${x}" y="${y}" font-family="Geist" font-size="${size}" font-weight="${weight}" text-anchor="${anchor}" fill="${fill}">${s}</text>`;
  const node = (x, y, w, h, name, subs) => {
    const cx = x + w / 2;
    const top = y + h / 2 - (subs.length * 16) / 2 + 5;
    return (
      `<rect x="${x + 0.5}" y="${y + 0.5}" width="${w - 1}" height="${h - 1}" rx="8" fill="${c.node}" stroke="${c.nodeEdge}"/>` +
      text(cx, top, name, { size: 14, weight: 600, fill: c.ink }) +
      subs.map((s, i) => text(cx, top + 17 + i * 16, s)).join("")
    );
  };
  const zone = (x, y, w, h, name) =>
    `<rect x="${x + 0.5}" y="${y + 0.5}" width="${w - 1}" height="${h - 1}" rx="12" fill="${c.zone}" stroke="${c.zoneEdge}"/>` +
    text(x + 20, y + 28, name, { size: 13, weight: 500, anchor: "start" });
  const arrow = (d, kind = "line") =>
    kind === "facts"
      ? `<path d="${d}" fill="none" stroke="${c.accent}" stroke-width="1.5" stroke-dasharray="5 4" marker-end="url(#facts)"/>`
      : `<path d="${d}" fill="none" stroke="${c.line}" stroke-width="1.5" marker-end="url(#line)"${kind === "both" ? ' marker-start="url(#line)"' : ""}/>`;
  const label = (x, y, s, w) =>
    `<rect x="${x - w / 2}" y="${y - 10}" width="${w}" height="20" fill="${c.paper}"/>` + text(x, y + 4, s, { fill: c.accent, weight: 500 });
  const head = (id, fill) =>
    `<marker id="${id}" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M0 0 8 4 0 8z" fill="${fill}"/></marker>`;

  return `<svg xmlns="http://www.w3.org/2000/svg" width="${W}" height="${H}" viewBox="0 0 ${W} ${H}" role="img" aria-labelledby="t d">
<title id="t">How keelgate works</title>
<desc id="d">People start work in the console or the API, and your systems start it through triggers. The agent control plane starts an agent and its sandbox in the organization's own network. The egress gateway is the only way out of that network. For each request it uses who is calling, from the agent control plane, and what is allowed, from policy, and it adds the credential. It leads to the model gateway, the tool gateway and outside services.</desc>
<defs>${head("line", c.line)}${head("facts", c.accent)}</defs>
<rect x="0.5" y="0.5" width="${W - 1}" height="${H - 1}" rx="16" fill="${c.paper}" stroke="${c.edge}"/>
${zone(208, 24, 352, 420, "Control plane")}
${zone(592, 24, 184, 288, "Organization network")}
${arrow("M176 118H226")}
${arrow("M176 238H226")}
${arrow("M372 118H382Q390 118 390 126V170Q390 178 398 178H408")}
${arrow("M372 238H382Q390 238 390 230V186Q390 178 398 178H408")}
${arrow("M544 178H568Q576 178 576 170V114Q576 106 584 106H610")}
${arrow("M684 142V206", "both")}
${arrow("M756 106H798")}
${arrow("M756 242H798")}
${arrow("M936 100H966")}
${arrow("M936 174H966")}
${arrow("M936 248H966")}
${arrow("M477 210V336Q477 344 485 344H836Q844 344 844 336V278", "facts")}
${arrow("M372 392H892Q900 392 900 384V278", "facts")}
${node(24, 88, 152, 60, "People", ["console or API"])}
${node(24, 208, 152, 60, "Your systems", ["events and schedules"])}
${node(228, 88, 144, 60, "Console and API", ["sign-in, roles"])}
${node(228, 208, 144, 60, "Triggers", ["choose the agent"])}
${node(410, 146, 134, 64, "Agents", ["runs, budgets, grades"])}
${node(228, 362, 144, 60, "Policy", ["roles and grants"])}
${node(612, 72, 144, 68, "Agent", ["Claude Code, Codex", "or OpenCode"])}
${node(612, 208, 144, 68, "Sandbox", ["files, commands", "and services"])}
<rect x="801" y="73" width="134" height="202" rx="8" fill="${c.tint}" stroke="${c.accent}" stroke-width="1.5"/>
${text(868, 146, "Egress gateway", { size: 14, weight: 600, fill: c.ink })}
${text(868, 170, "the only way out")}
${text(868, 188, "checks each request")}
${text(868, 206, "adds the credential")}
${node(968, 72, 136, 56, "Models", ["routed and metered"])}
${node(968, 146, 136, 56, "MCP tools", ["allowed one by one"])}
${node(968, 220, 136, 56, "Other services", ["Git, registries, APIs"])}
${label(684, 344, "who is calling", 100)}
${label(684, 392, "what is allowed", 108)}
</svg>
`;
}

for (const [name, colors] of Object.entries(THEMES))
  fs.writeFileSync(path.join(out, `how-it-works-${name}.svg`), outlineText(draw(colors)));

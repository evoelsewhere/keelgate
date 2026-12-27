// Draws the diagrams of the READMEs in the light and the dark theme:
//   node tools/diagrams/readme.mjs
// writes .github/assets/{how-it-works,factory,platforms,platforms-phone,templates,
// templates-phone,harnesses,harnesses-phone}-{light,dark}.svg. Text is outlined, so they render the same on GitHub.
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

/** The shapes both diagrams are made of, in one theme's colours. */
function shapes(c) {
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

  return { text, node, zone, arrow, label, head };
}

function howItWorks(c) {
  const H = 468;
  const { text, node, zone, arrow, label, head } = shapes(c);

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
${node(612, 72, 144, 68, "Agent", ["Claude Code, Codex", "or Evo Harness"])}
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

// The stages, agents and limits of flow.json in github.com/evoelsewhere/keelgate-factory.
function factory(c) {
  const H = 572;
  const { text, node, zone, arrow, label, head } = shapes(c);
  const title = (x, y, s) => text(x, y, s, { size: 13, weight: 500, anchor: "start" });
  const outside = (x, y, w, h, name, subs) =>
    node(x, y, w, h, name, subs).replace(`fill="${c.node}" stroke="${c.nodeEdge}"`, `fill="${c.paper}" stroke="${c.line}" stroke-dasharray="4 4"`);
  const person = (x, y, w, h, name, subs) =>
    node(x, y, w, h, name, subs).replace(`fill="${c.node}" stroke="${c.nodeEdge}"`, `fill="${c.tint}" stroke="${c.accent}" stroke-width="1.5"`);
  const back = (d, end = "") => `<path d="${d}" fill="none" stroke="${c.line}" stroke-width="1.5" stroke-dasharray="5 4"${end}/>`;
  const returns = (x, y) =>
    `<rect x="${x - 68}" y="${y - 10}" width="136" height="20" fill="${c.zone}"/>` + text(x, y + 4, "fails, twice at most");
  const asked = (d) => `<path d="${d}" fill="none" stroke="${c.accent}" stroke-width="1.5" marker-end="url(#asked)"/>`;
  const step = (x, w, s) =>
    `<rect x="${x + 0.5}" y="504.5" width="${w - 1}" height="35" rx="8" fill="${c.node}" stroke="${c.nodeEdge}"/>` + text(x + w / 2, 526, s, { fill: c.ink });

  return `<svg xmlns="http://www.w3.org/2000/svg" width="${W}" height="${H}" viewBox="0 0 ${W} ${H}" role="img" aria-labelledby="t d">
<title id="t">The factory: how keelgate develops keelgate</title>
<desc id="d">An issue with the label stage:spec goes through spec, spec check and spec review on the issue, then through build, build check, QA and review on the pull request. A check that fails returns the ticket, twice at most. A person merges, and answers when an agent asks. The coordinator carries out the answer, and the watcher restarts a ticket that stands still. Between two stations the agent comments its verdict, flow.py sets the label, GitHub sends the event and a trigger starts the next agent.</desc>
<defs>${head("line", c.line)}${head("asked", c.accent)}</defs>
<rect x="0.5" y="0.5" width="${W - 1}" height="${H - 1}" rx="16" fill="${c.paper}" stroke="${c.edge}"/>
${zone(188, 24, 668, 448, "On the issue")}
${title(208, 200, "On the pull request")}
${title(208, 376, "Around them")}
${arrow("M156 102H206")}
${arrow("M344 102H370")}
${arrow("M508 102H534")}
${arrow("M672 102H680Q688 102 688 110V208Q688 216 680 216H284Q276 216 276 224V234")}
${back("M440 136V162M604 136V154Q604 162 596 162H284Q276 162 276 154V138", ' marker-end="url(#line)"')}
${returns(358, 162)}
${arrow("M344 270H370")}
${arrow("M508 270H534")}
${arrow("M672 270H698")}
${back("M440 304V338M604 304V338M768 304V330Q768 338 760 338H284Q276 338 276 330V306", ' marker-end="url(#line)"')}
${returns(358, 338)}
${arrow("M188 270H158")}
${asked("M836 270H966")}
${asked("M856 408H966")}
${asked("M968 432H838")}
${outside(24, 68, 132, 68, "Ticket", ["an issue labeled", "stage:spec"])}
${node(208, 68, 136, 68, "Spec", ["scoper", "writes it"])}
${node(372, 68, 136, 68, "Spec check", ["spec-verifier", "tests its claims"])}
${node(536, 68, 136, 68, "Spec review", ["po or a person", "approves it"])}
${outside(24, 236, 132, 68, "Project board", ["shows the stage"])}
${node(208, 236, 136, 68, "Build", ["builder", "opens the PR"])}
${node(372, 236, 136, 68, "Build check", ["build-verifier", "and risk-reviewer"])}
${node(536, 236, 136, 68, "QA", ["qa", "uses the change"])}
${node(700, 236, 136, 68, "Review", ["po or a person", "accepts it"])}
${person(968, 236, 136, 68, "Merge", ["a person", "on GitHub"])}
${node(208, 392, 300, 56, "Watcher", ["hourly, restarts a stuck ticket once"])}
${node(536, 392, 300, 56, "Coordinator", ["carries out what the person says"])}
${person(968, 386, 136, 68, "A person", ["at needs:human", "answers or decides"])}
${label(912, 270, "accepted", 68)}
${label(912, 408, "asks", 48)}
${label(912, 432, "comment", 64)}
${title(24, 526, "From one station to the next")}
${step(212, 196, "The agent comments its verdict")}
${arrow("M408 522H434")}
${step(436, 176, "flow.py sets the next label")}
${arrow("M612 522H638")}
${step(640, 180, "GitHub sends the event")}
${arrow("M820 522H846")}
${step(848, 256, "A trigger starts the next agent")}
</svg>
`;
}

// The platforms with a trigger built in, each with its mark in .github/assets/platforms.
const PLATFORMS = [
  ["GitHub", { light: "github-light", dark: "github-dark" }],
  ["GitLab", "gitlab"],
  ["Slack", "slack"],
  ["Atlassian Jira", "atlassian"],
  ["Plane", { light: "plane-light", dark: "plane-dark" }],
  ["Alertmanager", "alertmanager"],
];

// The tools that a template connects (backend/internal/triggers/templates), with their marks in the same folder.
// ServiceNow's is in no free icon set, so it has the clipboard of the console.
const TEMPLATES = [
  ["Datadog", { light: "datadog-light", dark: "datadog-dark" }],
  ["Dynatrace", "dynatrace"],
  ["Elastic", "elastic"],
  ["Grafana", "grafana"],
  ["PagerDuty", "pagerduty"],
  ["Sentry", { light: "sentry-light", dark: "sentry-dark" }],
  ["ServiceNow", "servicenow"],
  ["Zabbix", "zabbix"],
];

const BUILT_IN = "Platforms with triggers built in";
const BY_TEMPLATE = "Tools connected by a template";

/** The paths of a mark, a drawing of 24 by 24. `file` is its name, or one name for each theme. */
const markOf = (folder, file, theme) =>
  fs.readFileSync(path.join(out, folder, `${file[theme] ?? file}.svg`), "utf8").match(/<path\b[^>]*>/g).join("");

/** Platforms or tools as tiles that fill the width, in `columns` columns. */
function platforms(c, theme, list, title, { width, columns, height }) {
  const GAP = 12;
  const MARK = 36;
  const { text } = shapes(c);
  const w = (width - GAP * (columns - 1)) / columns;
  const H = Math.ceil(list.length / columns) * (height + GAP) - GAP;
  const tiles = list.map(([name, file], i) => {
    const x = (i % columns) * (w + GAP);
    const y = Math.floor(i / columns) * (height + GAP);
    const paths = markOf("platforms", file, theme);
    const top = y + (height - MARK - 28) / 2;
    return (
      `<rect x="${x + 0.5}" y="${y + 0.5}" width="${w - 1}" height="${height - 1}" rx="12" fill="${c.paper}" stroke="${c.edge}"/>` +
      `<g transform="translate(${x + (w - MARK) / 2} ${top}) scale(${MARK / 24})">${paths}</g>` +
      text(x + w / 2, top + MARK + 26, name, { size: 15, weight: 500, fill: c.ink })
    );
  });
  return `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${H}" viewBox="0 0 ${width} ${H}" role="img" aria-labelledby="t">
<title id="t">${title}: ${list.map(([name]) => name).join(", ")}</title>
${tiles.join("\n")}
</svg>
`;
}

// The harnesses, each with its mark in .github/assets/harnesses, and what of a harness works in all of them.
const HARNESSES = [
  ["Claude Code", "By Anthropic", "claude-code"],
  ["Codex", "By OpenAI", { light: "codex-light", dark: "codex-dark" }],
  ["Evo Harness", "Open source, for any model", { light: "evo-harness-light", dark: "evo-harness-dark" }],
];
const PARTS = ["Plugins", "Skills", "Commands", "Subagents", "Rules", "MCP servers"];

/** The harnesses as cards in `columns` columns, over their parts in `partColumns`. */
function harnesses(c, theme, { width, columns, height, partColumns }) {
  const GAP = 12;
  const MARK = 48;
  const PART = 48;
  const { text } = shapes(c);
  const w = (width - GAP * (columns - 1)) / columns;
  const cards = HARNESSES.map(([name, said, file], i) => {
    const x = (i % columns) * (w + GAP);
    const y = Math.floor(i / columns) * (height + GAP);
    const left = x + 28;
    const middle = y + height / 2;
    return (
      `<rect x="${x + 0.5}" y="${y + 0.5}" width="${w - 1}" height="${height - 1}" rx="12" fill="${c.paper}" stroke="${c.edge}"/>` +
      `<g transform="translate(${left} ${middle - MARK / 2}) scale(${MARK / 24})">${markOf("harnesses", file, theme)}</g>` +
      text(left + MARK + 20, middle - 2, name, { size: 23, weight: 600, fill: c.ink, anchor: "start" }) +
      text(left + MARK + 20, middle + 21, said, { size: 14, anchor: "start" })
    );
  });
  const top = Math.ceil(HARNESSES.length / columns) * (height + GAP);
  const pw = (width - GAP * (partColumns - 1)) / partColumns;
  const parts = PARTS.map((name, i) => {
    const x = (i % partColumns) * (pw + GAP);
    const y = top + Math.floor(i / partColumns) * (PART + GAP);
    return (
      `<rect x="${x + 0.5}" y="${y + 0.5}" width="${pw - 1}" height="${PART - 1}" rx="${PART / 2 - 0.5}" fill="none" stroke="${c.edge}"/>` +
      text(x + pw / 2, y + PART / 2 + 5, name, { size: 15, weight: 500, fill: c.ink })
    );
  });
  const H = top + Math.ceil(PARTS.length / partColumns) * (PART + GAP) - GAP;
  return `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${H}" viewBox="0 0 ${width} ${H}" role="img" aria-labelledby="t">
<title id="t">${HARNESSES.map(([name]) => name).join(", ")}, each with ${PARTS.join(", ")}</title>
${[...cards, ...parts].join("\n")}
</svg>
`;
}

for (const [name, colors] of Object.entries(THEMES)) {
  fs.writeFileSync(path.join(out, `how-it-works-${name}.svg`), outlineText(howItWorks(colors)));
  fs.writeFileSync(path.join(out, `factory-${name}.svg`), outlineText(factory(colors)));
  fs.writeFileSync(path.join(out, `platforms-${name}.svg`), outlineText(platforms(colors, name, PLATFORMS, BUILT_IN, { width: W, columns: 6, height: 116 })));
  fs.writeFileSync(path.join(out, `platforms-phone-${name}.svg`), outlineText(platforms(colors, name, PLATFORMS, BUILT_IN, { width: 480, columns: 3, height: 108 })));
  fs.writeFileSync(path.join(out, `templates-${name}.svg`), outlineText(platforms(colors, name, TEMPLATES, BY_TEMPLATE, { width: W, columns: 8, height: 116 })));
  fs.writeFileSync(path.join(out, `templates-phone-${name}.svg`), outlineText(platforms(colors, name, TEMPLATES, BY_TEMPLATE, { width: 480, columns: 4, height: 108 })));
  fs.writeFileSync(path.join(out, `harnesses-${name}.svg`), outlineText(harnesses(colors, name, { width: W, columns: 3, height: 132, partColumns: 6 })));
  fs.writeFileSync(path.join(out, `harnesses-phone-${name}.svg`), outlineText(harnesses(colors, name, { width: 480, columns: 1, height: 100, partColumns: 3 })));
}

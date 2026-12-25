/**
 * The command for macOS and Linux. It runs in a child `sh`, so it behaves the same pasted into
 * bash or zsh, and a failure cannot close the person's terminal. The script has no `!`, which an
 * interactive shell may read as history, and nothing in it reads stdin, which is the script.
 */
import {
  CODEX_EFFORT_KEY,
  CODEX_EFFORT_LINE,
  KEY_VARIABLES,
  claudeVariables,
  codexConfig,
  evoConfig,
  markers,
  openCodeConfig,
  startLine,
  type Markers,
  type SetupPlan,
} from './plan';

export function shellQuote(value: string): string {
  const quoted = value.replace(/'/g, `'\\''`).replace(/!/g, `'"$(printf '\\041')"'`);
  return `'${quoted}'`;
}

const printLines = (lines: string[]) => `printf '%s\\n' ${lines.map(shellQuote).join(' ')}`;

const pair = (m: Markers) => `${shellQuote(m.begin)} ${shellQuote(m.end)}`;

const exportLine = (name: string, value: string) => `export ${name}=${shellQuote(value)}`;

// BINMODE keeps gawk on Git Bash from dropping the carriage returns of a file it copies.
const HELPERS = `refuse() {
  printf 'Nothing was changed: %s\\n' "$1"
  printf '%s\\n' 'Add this yourself:'
  manual
  exit 1
}
sound() {
  [ -f "$1" ] || return 0
  B="$2" E="$3" awk -v BINMODE=3 '
    { l = $0; sub(/\\r$/, "", l); if (NR == 1) sub(/^\\357\\273\\277/, "", l) }
    l == ENVIRON["B"] { n++; if (open) bad = 1; open = 1 }
    l == ENVIRON["E"] { m++; if (open == 0) bad = 1; open = 0 }
    END { if (bad || open || n > 1 || m > 1) exit 1 }
  ' "$1" || refuse "the setup markers in $1 are incomplete or repeated. Repair them first."
}
outside() {
  [ -f "$1" ] || return 0
  B="$2" E="$3" awk -v BINMODE=3 '
    { l = $0; sub(/\\r$/, "", l); if (NR == 1) sub(/^\\357\\273\\277/, "", l) }
    l == ENVIRON["B"] { skip = 1 }
    skip == 0 { print }
    l == ENVIRON["E"] { skip = 0 }
  ' "$1"
}
merge() {
  src="$1"
  [ -f "$src" ] || src=/dev/null
  B="$2" E="$3" NEW="$4" awk -v BINMODE=3 '
    function emit(x) { while ((getline x < ENVIRON["NEW"]) > 0) print x; done = 1 }
    { l = $0; sub(/\\r$/, "", l); if (NR == 1) sub(/^\\357\\273\\277/, "", l) }
    l == ENVIRON["B"] { emit(); skip = 1 }
    skip == 0 { print }
    l == ENVIRON["E"] { skip = 0 }
    END { if (done == 0) emit() }
  ' "$src"
}
save() {
  mkdir -p "$(dirname "$2")"
  cat "$1" > "$2"
}
assigns() {
  grep -Eq "^([^#]*[^A-Za-z0-9_#])?$1=" "$tmp/profile"
}`;

/** Which profile the person's shell reads; other shells are told what to add. */
const PROFILE = `case "\${SHELL:-}" in
  */zsh) rc="\${ZDOTDIR:-$HOME}/.zshrc" ;;
  */bash) rc="$HOME/.bashrc" ;;
  *) rc='' ;;
esac`;

const checkProfile = (
  block: Markers,
) => `[ -n "$rc" ] || refuse 'this command writes to zsh and bash only.'
sound "$rc" ${pair(block)}
outside "$rc" ${pair(block)} > "$tmp/profile"`;

/** The profile holds the key, so only its owner may read it, and that before the key is in it. */
const writeProfile = (
  block: Markers,
  lines: string[],
) => `${printLines([block.begin, ...lines, block.end])} > "$tmp/block"
merge "$rc" ${pair(block)} "$tmp/block" > "$tmp/new"
[ -e "$rc" ] || : > "$rc"
chmod 600 "$rc"
save "$tmp/new" "$rc"
printf 'Wrote %s\\n' "$rc"`;

function claudeCode(plan: SetupPlan) {
  const variables = claudeVariables(plan);
  const lines = variables.map(([name, value]) => exportLine(name, value));
  const block = markers(plan.slug, 'claude-code');
  const url = shellQuote(plan.baseUrl);
  return {
    manual: ['In your shell profile:', ...lines],
    body: `${checkProfile(block)}
for name in ${variables.map(([name]) => name).join(' ')}; do
  if assigns "$name"; then refuse "$rc already sets $name."; fi
done
if grep -qF ${shellQuote(block.begin)} "$rc" 2>/dev/null; then :; else
  [ -z "\${ANTHROPIC_BASE_URL:-}" ] || [ "$ANTHROPIC_BASE_URL" = ${url} ] ||
    refuse 'ANTHROPIC_BASE_URL is already set in this shell.'
  [ -z "\${ANTHROPIC_AUTH_TOKEN:-}" ] || [ "\${ANTHROPIC_BASE_URL:-}" = ${url} ] ||
    refuse 'ANTHROPIC_AUTH_TOKEN is already set in this shell.'
fi
${writeProfile(block, lines)}`,
  };
}

/**
 * Names the settings of a \`config.toml\` that the two blocks would repeat or replace. It follows
 * strings and brackets, so a line inside a multi-line value is not taken for a key or a table.
 */
const TOML_CONFLICTS = `awk -v BINMODE=3 '
  function bare(t) { gsub(/[ \\t"]/, "", t); gsub(q, "", t); return t }
  function ours(k) { return k == p || index(k, p ".") == 1 }
  BEGIN { q = sprintf("%c", 39); p = "model_providers." ENVIRON["NAME"] }
  {
    l = $0; sub(/\\r$/, "", l); if (NR == 1) sub(/^\\357\\273\\277/, "", l)
    if (length(ml) == 0 && depth == 0) {
      if (l ~ /^[ \\t]*\\[\\[?[^]=,]+\\]\\]?[ \\t]*(#.*)?$/) {
        t = l; sub(/#.*/, "", t); gsub(/[][]/, "", t); table = bare(t)
        if (ours(table)) print "[" p "]"
        next
      }
      if (index(l, "=") > 1 && l ~ /^[ \\t]*[^# \\t]/) {
        k = bare(substr(l, 1, index(l, "=") - 1))
        if (table == "" && k == "model_reasoning_effort") print k
        if (table == "" && (k == "model" || k == "model_provider" || k == "model_providers" || ours(k))) print k
        if (table == "model_providers" && ours(table "." k)) print table "." k
      }
    }
    n = length(l); s = ""
    for (i = 1; i <= n; i++) {
      c = substr(l, i, 1); three = substr(l, i, 3)
      if (length(ml)) {
        if (c == "\\\\" && ml == "\\"\\"\\"") { i++ } else if (three == ml) { ml = ""; i += 2 }
      } else if (length(s)) {
        if (c == "\\\\" && s == "\\"") { i++ } else if (c == s) { s = "" }
      } else if (three == "\\"\\"\\"" || three == q q q) { ml = three; i += 2 }
      else if (c == "\\"" || c == q) { s = c }
      else if (c == "#") { break }
      else if (c == "[" || c == "{") { depth++ }
      else if (c == "]" || c == "}") { depth-- }
    }
  }
'`;

function codex(plan: SetupPlan) {
  const { top, table } = codexConfig(plan);
  const topBlock = markers(plan.slug, 'codex');
  const tableBlock = markers(plan.slug, 'codex provider');
  const keyBlock = markers(plan.slug, 'codex');
  const keyLine = exportLine(KEY_VARIABLES.codex, plan.key);
  const manual = (lines: string[]) => [
    'At the start of ~/.codex/config.toml, before any [table]:',
    ...lines,
    'At the end of the same file:',
    ...table,
    'In your shell profile:',
    keyLine,
  ];
  // A person's own effort stays, so ours is left out: a key written twice is not valid TOML.
  const theirs = top.filter((line) => line !== CODEX_EFFORT_LINE);
  const printTop = (lines: string[]) =>
    `${printLines([topBlock.begin, ...lines, topBlock.end])} > "$tmp/top"`;
  return {
    manual: manual(top),
    body: `cfg="\${CODEX_HOME:-$HOME/.codex}/config.toml"
${checkProfile(keyBlock)}
sound "$cfg" ${pair(topBlock)}
sound "$cfg" ${pair(tableBlock)}
outside "$cfg" ${pair(topBlock)} > "$tmp/no-top"
outside "$tmp/no-top" ${pair(tableBlock)} > "$tmp/theirs"
NAME=${shellQuote(plan.slug)} ${TOML_CONFLICTS} "$tmp/theirs" > "$tmp/found"
own=''
if grep -qx ${CODEX_EFFORT_KEY} "$tmp/found"; then
  own=1
  manual() {
    ${printLines(manual(theirs))}
  }
fi
found=$(grep -vx ${CODEX_EFFORT_KEY} "$tmp/found" | tr '\\n' ' ')
[ -z "$found" ] || refuse "$cfg already sets $found"
if [ -n "$own" ]; then
  ${printTop(theirs)}
else
  ${printTop(top)}
fi
${printLines([tableBlock.begin, ...table, tableBlock.end])} > "$tmp/table"
merge "$tmp/no-top" ${pair(tableBlock)} "$tmp/table" > "$tmp/rest"
{
  if [ -f "$cfg" ] && [ "$(head -c 3 "$cfg")" = "$(printf '\\357\\273\\277')" ]; then printf '\\357\\273\\277'; fi
  cat "$tmp/top"
  awk -v BINMODE=3 'NR == 1 { sub(/^\\357\\273\\277/, "") } { print }' "$tmp/rest"
} > "$tmp/config"
save "$tmp/config" "$cfg"
printf 'Wrote %s\\n' "$cfg"
${writeProfile(keyBlock, [keyLine])}`,
  };
}

function openCode(plan: SetupPlan) {
  const config = openCodeConfig(plan);
  const block = markers(plan.slug, 'opencode');
  const path = `$HOME/.config/${plan.slug}/opencode.json`;
  // Double quotes: $HOME is expanded when the profile is read, and the slug needs no quoting.
  const lines = [`export OPENCODE_CONFIG="${path}"`, exportLine(KEY_VARIABLES.opencode, plan.key)];
  return {
    manual: [
      `Merge this into your OpenCode config, or save it as ~/.config/${plan.slug}/opencode.json:`,
      ...config,
      'In your shell profile:',
      ...lines,
    ],
    body: `file="${path}"
${checkProfile(block)}
[ "\${OPENCODE_CONFIG:-$file}" = "$file" ] || refuse "OPENCODE_CONFIG already names $OPENCODE_CONFIG."
if assigns OPENCODE_CONFIG; then refuse "$rc already sets OPENCODE_CONFIG."; fi
${printLines(config)} > "$tmp/opencode.json"
save "$tmp/opencode.json" "$file"
printf 'Wrote %s\\n' "$file"
${writeProfile(block, lines)}`,
  };
}

function evo(plan: SetupPlan) {
  const { block: fileBlock, lines: config } = evoConfig(plan);
  const block = markers(plan.slug, 'evo');
  const keyLine = exportLine(KEY_VARIABLES.evo, plan.key);
  return {
    manual: [
      'Merge this into ~/.evo/agent/models.json:',
      ...config,
      'In your shell profile:',
      keyLine,
    ],
    body: `file="\${EVO_CODING_AGENT_DIR:-$HOME/.evo/agent}/models.json"
${checkProfile(block)}
sound "$file" ${pair(fileBlock)}
if outside "$file" ${pair(fileBlock)} | grep -q '[^[:space:]]'; then refuse "$file already has settings of yours."; fi
${printLines([fileBlock.begin, ...config, fileBlock.end])} > "$tmp/models.json"
save "$tmp/models.json" "$file"
printf 'Wrote %s\\n' "$file"
${writeProfile(block, [keyLine])}`,
  };
}

const TOOLS = { 'claude-code': claudeCode, codex, opencode: openCode, evo };

const DELIMITER = 'CLI_SETUP';

export function posixCommand(plan: SetupPlan): string {
  const { manual, body } = TOOLS[plan.tool](plan);
  return `sh <<'${DELIMITER}'
{
set -eu
umask 077
export LC_ALL=C
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
manual() {
  ${printLines(manual)}
}
${HELPERS}
${PROFILE}
${body}
printf '%s\\n' ${shellQuote(startLine(plan))}
} </dev/null
${DELIMITER}`;
}

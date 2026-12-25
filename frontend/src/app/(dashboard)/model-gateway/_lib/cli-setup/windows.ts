/**
 * The command for Windows, for PowerShell 5.1 and 7. It is one `& { }` block, so a paste is
 * parsed as a whole and its variables do not stay in the person's session. It has no blank line,
 * which would end the block in a console without PSReadLine.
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

/** PowerShell reads the typographic single quotes as `'`, so they are doubled too. */
export function powershellQuote(value: string): string {
  return `'${value.replace(/['\u2018\u2019\u201a\u201b]/g, '$&$&')}'`;
}

/** Where the command reads and writes the person's environment variables: two script blocks. */
export interface UserEnvironment {
  read: string;
  write: string;
}

const WINDOWS_USER_ENVIRONMENT: UserEnvironment = {
  read: `{ param($name) [Environment]::GetEnvironmentVariable($name, 'User') }`,
  write: `{ param($name, $value) [Environment]::SetEnvironmentVariable($name, $value, 'User') }`,
};

const list = (lines: string[]) => `@(${lines.map(powershellQuote).join(', ')})`;

/** A setting this shell or the whole machine has is one the person's variable would hide. */
const HELPERS = `function Get-Setting($name) {
    $value = & $readUserEnv $name
    if (-not $value) { $value = [Environment]::GetEnvironmentVariable($name) }
    return $value
  }
  function Set-Setting($name, $value) {
    & $writeUserEnv $name $value
    Set-Item -LiteralPath "env:$name" -Value $value
  }
  function Write-Refusal($reason) {
    Write-Host "Nothing was changed: $reason"
    Write-Host 'Add this yourself:'
    $manual | ForEach-Object { Write-Host $_ }
  }`;

/** Files are read strictly as UTF-8, so a file in another encoding is left alone, not rewritten. */
const FILE_HELPERS = `$utf8 = New-Object System.Text.UTF8Encoding($false, $true)
  function Read-SetupFile($path) {
    $file = @{ Text = ''; Bom = $false }
    if (Test-Path -LiteralPath $path) {
      $bytes = [IO.File]::ReadAllBytes($path)
      $file.Bom = $bytes.Length -ge 3 -and $bytes[0] -eq 239 -and $bytes[1] -eq 187 -and $bytes[2] -eq 191
      $skip = 0
      if ($file.Bom) { $skip = 3 }
      $file.Text = $utf8.GetString($bytes, $skip, $bytes.Length - $skip)
    }
    return $file
  }
  function Write-SetupFile($path, $text, $bom) {
    $null = New-Item -ItemType Directory -Force -Path (Split-Path -Parent $path)
    [IO.File]::WriteAllText($path, $text, (New-Object System.Text.UTF8Encoding([bool]$bom)))
    Write-Host "Wrote $path"
  }`;

/** Splits a file around one marked block. Lines keep their own endings. */
const BLOCK_HELPERS = `function Split-Block($text, $begin, $end) {
    $lines = @([regex]::Split($text, '(?<=\\n)') | Where-Object { $_ })
    $starts = @()
    $ends = @()
    for ($i = 0; $i -lt $lines.Count; $i++) {
      $line = $lines[$i].TrimEnd([char[]]"\`r\`n")
      if ($line -ceq $begin) { $starts += $i }
      if ($line -ceq $end) { $ends += $i }
    }
    $split = @{ Sound = $true; Found = $false; Before = $text; After = '' }
    if ($starts.Count -eq 0 -and $ends.Count -eq 0) { return $split }
    if ($starts.Count -eq 1 -and $ends.Count -eq 1 -and $starts[0] -lt $ends[0]) {
      $split.Found = $true
      $split.Before = -join ($lines | Select-Object -First $starts[0])
      $split.After = -join ($lines | Select-Object -Skip ($ends[0] + 1))
    } else {
      $split.Sound = $false
    }
    return $split
  }`;

/** The same reading of TOML as the shell command's, so both refuse the same files. */
const TOML_CONFLICTS = `function Find-Conflict($text, $provider) {
    $table = ''
    $multi = ''
    $depth = 0
    $single = [string][char]39
    $triple = $single * 3
    $basic = '"' * 3
    $ours = '^' + [regex]::Escape($provider) + '(\\.|$)'
    foreach ($line in [regex]::Split($text, '\\r?\\n')) {
      if ($multi -eq '' -and $depth -eq 0) {
        if ($line -match '^[ \\t]*\\[\\[?[^\\]=,]+\\]\\]?[ \\t]*(#.*)?$') {
          $table = $line -replace '#.*', '' -replace '[\\[\\] \\t"]', '' -replace $single, ''
          if ($table -cmatch $ours) { "[$provider]" }
          continue
        }
        if ($line -match '^[ \\t]*[^# \\t=][^=]*=') {
          $key = $line.Substring(0, $line.IndexOf('=')) -replace '[ \\t"]', '' -replace $single, ''
          if ($table -eq '' -and $key -ceq 'model_reasoning_effort') { $key }
          if ($table -eq '' -and (@('model', 'model_provider', 'model_providers') -ccontains $key -or $key -cmatch $ours)) { $key }
          if ($table -ceq 'model_providers' -and "$table.$key" -cmatch $ours) { "$table.$key" }
        }
      }
      $quote = ''
      for ($i = 0; $i -lt $line.Length; $i++) {
        $c = [string]$line[$i]
        $three = $line.Substring($i, [Math]::Min(3, $line.Length - $i))
        if ($multi -ne '') {
          if ($c -eq '\\' -and $multi -eq $basic) { $i++ } elseif ($three -eq $multi) { $multi = ''; $i += 2 }
        } elseif ($quote -ne '') {
          if ($c -eq '\\' -and $quote -eq '"') { $i++ } elseif ($c -eq $quote) { $quote = '' }
        } elseif ($three -eq $basic -or $three -eq $triple) { $multi = $three; $i += 2 }
        elseif ($c -eq '"' -or $c -eq $single) { $quote = $c }
        elseif ($c -eq '#') { break }
        elseif ($c -eq '[' -or $c -eq '{') { $depth++ }
        elseif ($c -eq ']' -or $c -eq '}') { $depth-- }
      }
    }
  }`;

function claudeCode(plan: SetupPlan) {
  const variables = claudeVariables(plan);
  return {
    manual: [
      'These user environment variables:',
      ...variables.map(([name, value]) => `${name}=${value}`),
    ],
    body: `$settings = [ordered]@{}
  ${variables.map(([name, value]) => `$settings[${powershellQuote(name)}] = ${powershellQuote(value)}`).join('\n  ')}
  if ((Get-Setting 'ANTHROPIC_BASE_URL') -cne ${powershellQuote(plan.baseUrl)}) {
    foreach ($name in $settings.Keys) {
      $old = Get-Setting $name
      if ($old -and $old -cne $settings[$name]) { Write-Refusal "$name is already set."; return }
    }
  }
  foreach ($name in $settings.Keys) { Set-Setting $name $settings[$name] }`,
  };
}

const blockText = (m: Markers, lines: string[]) =>
  `@(${[m.begin, ...lines, m.end].map(powershellQuote).join(', ')})`;

function codex(plan: SetupPlan) {
  const { top, table } = codexConfig(plan);
  const topBlock = markers(plan.slug, 'codex');
  const tableBlock = markers(plan.slug, 'codex provider');
  const split = (text: string, m: Markers) =>
    `Split-Block ${text} ${powershellQuote(m.begin)} ${powershellQuote(m.end)}`;
  return {
    manual: [
      'At the start of .codex\\config.toml, before any [table]:',
      ...top,
      'At the end of the same file:',
      ...table,
      'This user environment variable:',
      `${KEY_VARIABLES.codex}=${plan.key}`,
    ],
    body: `${FILE_HELPERS}
  ${BLOCK_HELPERS}
  ${TOML_CONFLICTS}
  $codexHome = $env:CODEX_HOME
  if (-not $codexHome) { $codexHome = Join-Path $env:USERPROFILE '.codex' }
  $path = Join-Path $codexHome 'config.toml'
  $file = Read-SetupFile $path
  $newline = "\`r\`n"
  if ($file.Text.Contains("\`n") -and -not $file.Text.Contains($newline)) { $newline = "\`n" }
  $first = ${split('$file.Text', topBlock)}
  $rest = $first.Before + $first.After
  $second = ${split('$rest', tableBlock)}
  if (-not ($first.Sound -and $second.Sound)) { Write-Refusal "the setup markers in $path are incomplete or repeated. Repair them first."; return }
  $found = @(Find-Conflict ($second.Before + $second.After) ${powershellQuote(`model_providers.${plan.slug}`)})
  $lines = ${blockText(topBlock, top)}
  if ($found -ccontains '${CODEX_EFFORT_KEY}') {
    $found = @($found | Where-Object { $_ -cne '${CODEX_EFFORT_KEY}' })
    $lines = @($lines | Where-Object { $_ -cne ${powershellQuote(CODEX_EFFORT_LINE)} })
    $manual = @($manual | Where-Object { $_ -cne ${powershellQuote(CODEX_EFFORT_LINE)} })
  }
  if ($found) { Write-Refusal "$path already sets $($found -join ', ')."; return }
  $top = ($lines -join $newline) + $newline
  $table = (${blockText(tableBlock, table)} -join $newline) + $newline
  $before = $second.Before
  if (-not $second.Found -and $before -and -not $before.EndsWith("\`n")) { $before += $newline }
  Write-SetupFile $path ($top + $before + $table + $second.After) $file.Bom
  Set-Setting ${powershellQuote(KEY_VARIABLES.codex)} ${powershellQuote(plan.key)}`,
  };
}

function openCode(plan: SetupPlan) {
  const config = openCodeConfig(plan);
  const relative = `.config\\${plan.slug}\\opencode.json`;
  return {
    manual: [
      `Merge this into your OpenCode config, or save it as ${relative}:`,
      ...config,
      'These user environment variables:',
      `OPENCODE_CONFIG=<your profile>\\${relative}`,
      `${KEY_VARIABLES.opencode}=${plan.key}`,
    ],
    body: `${FILE_HELPERS}
  $path = Join-Path $env:USERPROFILE ${powershellQuote(relative)}
  $old = Get-Setting 'OPENCODE_CONFIG'
  if ($old -and $old -ne $path) { Write-Refusal "OPENCODE_CONFIG already names $old."; return }
  $config = ${list(config)}
  Write-SetupFile $path (($config -join "\`n") + "\`n") $false
  Set-Setting 'OPENCODE_CONFIG' $path
  Set-Setting ${powershellQuote(KEY_VARIABLES.opencode)} ${powershellQuote(plan.key)}`,
  };
}

function evo(plan: SetupPlan) {
  const { block, lines: config } = evoConfig(plan);
  return {
    manual: [
      'Merge this into .evo\\agent\\models.json:',
      ...config,
      'This user environment variable:',
      `${KEY_VARIABLES.evo}=${plan.key}`,
    ],
    body: `${FILE_HELPERS}
  ${BLOCK_HELPERS}
  $agentDir = $env:EVO_CODING_AGENT_DIR
  if (-not $agentDir) { $agentDir = Join-Path $env:USERPROFILE '.evo\\agent' }
  $path = Join-Path $agentDir 'models.json'
  $file = Read-SetupFile $path
  $split = Split-Block $file.Text ${powershellQuote(block.begin)} ${powershellQuote(block.end)}
  if (-not $split.Sound) { Write-Refusal "the setup markers in $path are incomplete or repeated. Repair them first."; return }
  if (($split.Before + $split.After).Trim()) { Write-Refusal "$path already has settings of yours."; return }
  Write-SetupFile $path ((${blockText(block, config)} -join "\`n") + "\`n") $false
  Set-Setting ${powershellQuote(KEY_VARIABLES.evo)} ${powershellQuote(plan.key)}`,
  };
}

const TOOLS = { 'claude-code': claudeCode, codex, opencode: openCode, evo };

export function powershellCommand(
  plan: SetupPlan,
  environment: UserEnvironment = WINDOWS_USER_ENVIRONMENT,
): string {
  const { manual, body } = TOOLS[plan.tool](plan);
  return `& {
  $ErrorActionPreference = 'Stop'
  $readUserEnv = ${environment.read}
  $writeUserEnv = ${environment.write}
  $manual = ${list(manual)}
  ${HELPERS}
  ${body}
  Write-Host ${powershellQuote(startLine(plan))}
}`;
}

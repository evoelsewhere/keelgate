#!/usr/bin/env bash
# Turns a pull request's fix record into an Evo Proof contract: the named test must fail on the old code and pass now.
# The Proven fix workflow runs the copy of this script that is on main, never the pull request's, so that a pull request
# cannot loosen the rules it is judged by. A record names a test. It never supplies a command.
#
# Reads BASE_SHA, PR_TITLE and PR_AUTHOR. Writes .proof/ci/contract.toml, and required=true|false to GITHUB_OUTPUT.

set -euo pipefail

MAX_FILES=10
MAX_LINES=300
HEADINGS=(Problem Evidence Cause Fix Risk)

stop() { echo "::error::$1"; exit 1; }
result() { echo "required=$1" >> "${GITHUB_OUTPUT:-/dev/stdout}"; }

start=$(git merge-base "$BASE_SHA" HEAD) || stop "This branch shares no history with its base."

records=$(git diff --name-only --no-renames --diff-filter=A "$start" HEAD -- docs/fixes \
  | grep -E '^docs/fixes/[0-9]+\.md$' || true)

if [ -z "$records" ]; then
  # An agent must prove its fixes. For a person the record is optional.
  if [[ "$PR_AUTHOR" == *"[bot]" || "$PR_AUTHOR" == keelgate-bot ]] && [[ "$PR_TITLE" =~ ^fix[\(:!] ]]; then
    stop "A fix by an agent needs a new fix record, docs/fixes/<issue>.md. See docs/fixes/README.md."
  fi
  echo "::notice::Nothing was proven: this pull request adds no fix record."
  result false
  exit 0
fi
[ "$(wc -l <<< "$records")" -eq 1 ] || stop "Add one fix record per pull request, not several."

record=$(git show "HEAD:$records" | tr -d '\r')
for heading in "${HEADINGS[@]}"; do
  awk -v h="## $heading" '
    $0 == h { inside = 1; next }
    /^## / { inside = 0 }
    inside && !/^[[:space:]]*(<!--.*)?$/ { found = 1 }
    END { exit !found }' <<< "$record" || stop "$records has no answer under '## $heading'."
done

proof=$(grep -E '^Proof:' <<< "$record" || true)
if [[ "$proof" =~ ^Proof:\ go\ (backend/([A-Za-z0-9_/.-]+)/[A-Za-z0-9_.-]+_test\.go)\ (Test[A-Za-z0-9_]+)$ ]]; then
  file=${BASH_REMATCH[1]} package=${BASH_REMATCH[2]} name=${BASH_REMATCH[3]}
  cwd=backend
  command="go test ./$package -count=1 -run ^$name\$"
  expected="--- FAIL: $name "
  copy="copy = [\"$file\"]"
elif [[ "$proof" =~ ^Proof:\ typecheck\ frontend/([A-Za-z0-9_/.-]+\.tsx?)$ ]]; then
  file=frontend/${BASH_REMATCH[1]}
  cwd=frontend
  # The old code is checked out in a clean folder, without its dependencies.
  command="pnpm install --frozen-lockfile --prefer-offline --silent && pnpm exec tsc --noEmit"
  expected="${BASH_REMATCH[1]}("
  copy=""
else
  stop "$records needs one line 'Proof: go <test file> <test name>' or 'Proof: typecheck <file>'."
fi
[[ "$file" != *..* ]] || stop "The proof file must be inside the repository."
git cat-file -e "HEAD:$file" 2>/dev/null || stop "$file is not in this pull request's branch."

lines=$(git diff --numstat --no-renames "$start" HEAD | awk '{ n += $1 + $2 } END { print n + 0 }')
[ "$lines" -le "$MAX_LINES" ] || stop "The change is $lines lines. The limit for a fix is $MAX_LINES."

# Some fixes must change an existing test, so this asks a person to look and does not fail.
weakened=$(git diff --numstat --no-renames "$start" HEAD | awk '$2 > 0 { print $3 }' \
  | grep -E '(_test\.go|\.(test|spec)\.tsx?)$|/testdata/|^frontend/e2e/' | paste -sd ' ' - || true)
[ -z "$weakened" ] || echo "::warning::Existing test files lost lines. Check that no test was weakened: $weakened"

mkdir -p .proof/ci
cat > .proof/ci/contract.toml <<EOF
schema = "evo-proof/v1"
id = "proven-fix"
goal = "$records is proven"

[[checks]]
id = "fails-first"
kind = "baseline"
base = "$start"
command = '$command'
mode = "fails_on_base"
base_contains = "$expected"
$copy
cwd = "$cwd"
timeout_secs = 600

[[checks]]
id = "size"
kind = "git"
base = "$start"
max_changed_files = $MAX_FILES
EOF
cat .proof/ci/contract.toml
result true

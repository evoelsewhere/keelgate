import assert from 'node:assert/strict'
import { test } from 'node:test'
import { readFileSync } from 'node:fs'
import { CHECKLIST, SCREENS, check, pictureProblem } from './check-evidence.mjs'

const file = (filename, status = 'modified') => ({ filename, status })
const GO = [file('backend/internal/agents/run.go')]
const UI = [file('frontend/src/components/option-row.tsx')]
const upload = (n) => `https://github.com/user-attachments/assets/00000000-0000-0000-0000-00000000000${n}`

const WHY = `## What and why

A run that was stopped while it started stayed in "starting" for half an hour. It now ends at once, and says who stopped it.
`
const TESTED = `## How it was tested

\`\`\`text
$ go test ./internal/agents -run TestStop
ok  	internal/agents	1.204s
\`\`\`
`
const screens = (names = SCREENS.map(([name]) => name), url = (i) => upload(i)) =>
  `## Screens\n\n${names.map((name, i) => `### ${name}\n\n![${name}](${url(i)})\n`).join('\n')}`

const items = (line = (name) => `- [x] **${name}**: yes`) => `## Checklist\n\n${CHECKLIST.map(line).join('\n')}\n`
/** The problems of a description, with a finished checklist unless it brings its own. */
const problems = (body, files) =>
  check({ body: body?.includes('## Checklist') ? body : `${body ?? ''}\n${items()}`, files }).problems

test('a change with a reason and the output of its test passes', () => {
  assert.deepEqual(problems(WHY + TESTED, GO), [])
  assert.deepEqual(problems((WHY + TESTED).replaceAll('\n', '\r\n'), GO), [])
})

test('an empty description, and the template as it is, lack everything', () => {
  assert.equal(check({ body: null, files: GO }).problems.length, 3)
  assert.equal(problems('## What and why\n\n<!-- What this change does and the problem it solves, at length, in full sentences. -->\n\n## How it was tested\n', GO).length, 2)
})

test('a claim, a command alone or an output without its command is no output', () => {
  const tested = (text) => problems(`${WHY}## How it was tested\n\n${text}\n`, GO)
  assert.match(tested('All tests pass.')[0], /shows no output/)
  assert.equal(tested('```\n$ go test ./...\n```').length, 1)
  assert.equal(tested('```\n$ go test ./...\n$ go vet ./...\n```').length, 1)
  assert.equal(tested('```\nok\n```').length, 1)
  assert.equal(tested('<!--\n```\n$ go test ./...\nok\n```\n-->').length, 1)
})

test('output elsewhere in the description does not count, output below a smaller heading does', () => {
  assert.equal(problems(`${WHY}${TESTED.replace('How it was tested', 'Notes')}`, GO).length, 1)
  assert.deepEqual(problems(`${WHY}${TESTED.replace('tested\n', 'tested\n\n### After\n')}`, GO), [])
})

test('a heading inside a code block ends no section', () => {
  assert.deepEqual(problems(`${WHY}## How it was tested\n\n\`\`\`\n## not a heading\n$ make check\nok\n\`\`\`\n`, GO), [])
})

test('a documentation change needs its reason only', () => {
  assert.deepEqual(problems(WHY, [file('README.md'), file('docs/diagrams/a.html')]), [])
  assert.equal(problems(WHY, [file('README.md'), GO[0]]).length, 1)
})

test('a change of the console needs a picture of its own at every size', () => {
  assert.deepEqual(problems(WHY + TESTED + screens(), UI), [])
  assert.equal(problems(WHY + TESTED, UI).length, SCREENS.length)
  assert.match(problems(WHY + TESTED + screens(['Mobile', 'Laptop', 'Desktop']), UI)[0], /"Tablet".*768/)
  assert.equal(problems(WHY + TESTED + screens(undefined, () => upload(1)), UI).length, SCREENS.length - 1)
  assert.equal(problems(WHY + TESTED + screens(undefined, (i) => `https://example.com/${i}.png`), UI).length, SCREENS.length)
})

test('tests, stories, API routes and removed files are no change of a screen', () => {
  const files = [
    file('frontend/src/components/option-row.test.tsx'),
    file('frontend/src/components/option-row.stories.tsx'),
    file('frontend/src/app/api/runs/route.ts'),
    file('frontend/src/components/old.tsx', 'removed'),
  ]
  assert.deepEqual(problems(WHY + TESTED, files), [])
})

test('a picture that is gone or is no picture fails, a server that cannot answer does not', async () => {
  const look = (status, type) =>
    pictureProblem({ name: 'Mobile', url: upload(1) }, async () => new Response(null, { status, headers: { 'content-type': type } }))
  assert.equal(await look(200, 'image/png'), undefined)
  assert.equal(await look(200, 'video/mp4'), undefined)
  assert.match(await look(404, 'text/html'), /does not open/)
  assert.match(await look(200, 'text/html'), /not a picture/)
  assert.equal(await look(503, 'text/html'), undefined)
  assert.equal(await pictureProblem({ name: 'Mobile', url: upload(1) }, async () => { throw new Error('offline') }), undefined)
})

test('the template holds every item of the checklist, and is open as it is', () => {
  const template = readFileSync(new URL('../PULL_REQUEST_TEMPLATE.md', import.meta.url), 'utf8')
  const found = check({ body: template, files: GO }).problems.filter((p) => p.startsWith('"Checklist"'))
  assert.equal(found.length, 1)
  assert.match(found[0], new RegExp(`open at ${CHECKLIST.join(', ')}\\.`))
  assert.deepEqual(problems(WHY + TESTED + template.slice(template.indexOf('## Checklist')).replaceAll('- [ ]', '- [x]'), GO), [])
})

test('an item is ticked or says why it does not apply', () => {
  const only = (name, line) => problems(WHY + TESTED + items((n) => (n === name ? line : `- [x] **${n}**: yes`)), GO)
  assert.deepEqual(only('Tenant', '- [ ] **Tenant**: every query. n/a: no query changes'), [])
  assert.deepEqual(only('Tenant', '- [ ] **Tenant**: every query.\n  N/A, it has no storage'), [])
  assert.match(only('Tenant', '- [ ] **Tenant**: every query.')[0], /open at Tenant\./)
  assert.match(only('Tenant', '- [ ] **Tenant**: every query. n/a')[0], /open at Tenant\./)
  assert.match(only('Tenant', 'Nothing here')[0], /lacks Tenant\./)
})

test('a checklist is not asked of a documentation change', () => {
  assert.deepEqual(check({ body: WHY, files: [file('README.md')] }).problems, [])
})

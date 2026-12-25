// Checks that a pull request shows evidence that it works, in its description. Called from evidence.yml.
//
// It reads the description, the changed files and the labels from the API, and runs no code of the
// pull request. It cannot judge whether the evidence is true: that is for the reviewer.
import { appendFileSync } from 'node:fs'
import { pathToFileURL } from 'node:url'

/** The sizes that a change of the console is shown at, in CSS pixels. */
export const SCREENS = [
  ['Mobile', 375],
  ['Tablet', 768],
  ['Laptop', 1280],
  ['Desktop', 1920],
]
/** The items of the template's checklist, by their first words. Each is ticked, or says why it does not apply. */
export const CHECKLIST = [
  'Access',
  'Tenant',
  'Secrets',
  'Outage',
  'Restart',
  'Races',
  'Limits',
  'Truth',
  'Old data',
  'Rollout',
  'Test',
  'Interface',
  'Docs',
]
export const WAIVER = 'evidence-waived'
const WHY_LENGTH = 80
const UPLOAD = /https:\/\/github\.com\/user-attachments\/assets\/[0-9a-f-]{36}/g

const isDocs = (path) => /\.mdx?$/.test(path) || /^(docs|\.github\/assets)\//.test(path)
const isScreen = (path) =>
  /^frontend\/src\/.*\.(tsx|css)$/.test(path) &&
  !/\.(test|stories)\.tsx$|mock-data|\/hades\/src\/docs\//.test(path)

/** The description as headings, each with the text and the code blocks up to the next heading. */
export function parse(body) {
  const parts = [{ level: 0, title: '', text: '', blocks: [] }]
  let fence = null
  for (const line of body.replace(/\r/g, '').replace(/<!--[\s\S]*?-->/g, '').split('\n')) {
    const part = parts.at(-1)
    const mark = line.match(/^\s*(`{3,}|~{3,})/)?.[1]
    if (fence) {
      if (mark?.startsWith(fence)) fence = null
      else part.blocks.at(-1).push(line)
      continue
    }
    if (mark) {
      fence = mark
      part.blocks.push([])
      continue
    }
    const heading = line.match(/^(#{1,6})\s+(.*?)[\s#]*$/)
    if (heading) parts.push({ level: heading[1].length, title: heading[2], text: '', blocks: [] })
    else part.text += `${line}\n`
  }
  return parts
}

/** The part under a heading that starts with these words, with the parts below it. */
function section(parts, title) {
  const start = parts.findIndex((p) => p.title.toLowerCase().startsWith(title.toLowerCase()))
  if (start < 0) return null
  const end = parts.findIndex((p, i) => i > start && p.level <= parts[start].level)
  return parts.slice(start, end < 0 ? undefined : end)
}

/** A command after `$ `, with a line of what it printed below it. */
const showsOutput = (block) => {
  const lines = block.filter((line) => line.trim() !== '')
  return lines.some((line, i) => /^\s*\$ \S/.test(line) && i + 1 < lines.length && !/^\s*\$ /.test(lines[i + 1]))
}

/** What the checklist lacks: an item that is gone, or one that is neither ticked nor explained. */
function openItems(checklist) {
  const lines = (checklist ?? []).flatMap((p) => p.text.split('\n'))
  const missing = []
  const open = []
  for (const name of CHECKLIST) {
    const at = lines.findIndex((line) => new RegExp(`^\\s*[-*] \\[[ xX]\\] \\*\\*${name}\\*\\*`).test(line))
    if (at < 0) {
      missing.push(name)
      continue
    }
    // The reason may go on below the item, up to the next one.
    const next = lines.findIndex((line, i) => i > at && /^\s*([-*] |\*\*)/.test(line))
    const item = lines.slice(at, next < 0 ? undefined : next).join(' ')
    const ticked = /^\s*[-*] \[[xX]\]/.test(item)
    if (!ticked && !/\bn\/a\b\W*\w+\W+\w+/i.test(item)) open.push(name)
  }
  const problems = []
  if (missing.length > 0) problems.push(`"Checklist" lacks ${missing.join(', ')}. Copy the items from the template.`)
  if (open.length > 0)
    problems.push(`"Checklist" is open at ${open.join(', ')}. Tick each one, or write after it why it does not apply: "n/a: the reason".`)
  return problems
}

/** What the description lacks, and the pictures to look up. */
export function check({ body, files }) {
  const problems = []
  const pictures = []
  const parts = parse(body ?? '')

  const why = section(parts, 'What and why')
  const prose = (why ?? []).map((p) => p.text).join(' ').replace(/!?\[[^\]]*\]\([^)]*\)|<[^>]+>|https?:\/\/\S+/g, '')
  if (prose.replace(/\s+/g, ' ').trim().length < WHY_LENGTH)
    problems.push('"What and why" says too little. Write what was wrong or missing, and what this changes.')

  const paths = files.filter((f) => f.status !== 'removed').map((f) => f.filename)
  if (!files.every((f) => isDocs(f.filename))) {
    const tested = section(parts, 'How it was tested')
    if (!tested?.some((p) => p.blocks.some(showsOutput)))
      problems.push(
        '"How it was tested" shows no output. Add a code block with the command after "$ " and what it printed below it.',
      )
    problems.push(...openItems(section(parts, 'Checklist')))
  }

  if (paths.some(isScreen)) {
    const screens = section(parts, 'Screens') ?? []
    const seen = new Map()
    for (const [name, width] of SCREENS) {
      const own = section(screens.slice(1), name) ?? []
      const urls = own.flatMap((p) => p.text.match(UPLOAD) ?? [])
      if (urls.length === 0) {
        problems.push(`"Screens" has no picture under "${name}". Upload one taken at ${width} pixels.`)
        continue
      }
      for (const url of new Set(urls)) {
        if (seen.has(url)) problems.push(`"${name}" and "${seen.get(url)}" show the same picture.`)
        else {
          seen.set(url, name)
          pictures.push({ name, url })
        }
      }
    }
  }
  return { problems, pictures }
}

/** Why a picture does not count, or undefined. An answer that says nothing about it, such as a full server, passes. */
export async function pictureProblem({ name, url }, get = fetch) {
  let res
  try {
    res = await get(url, { signal: AbortSignal.timeout(20_000) })
  } catch {
    return undefined
  }
  await res.body?.cancel()
  if (res.status === 429 || res.status >= 500) return undefined
  if (!res.ok) return `The picture under "${name}" does not open: ${url}`
  if (!/^(image|video)\//.test(res.headers.get('content-type') ?? ''))
    return `The file under "${name}" is not a picture or a video: ${url}`
  return undefined
}

async function main() {
  const { GITHUB_REPOSITORY: repo, PR_NUMBER: number, GH_TOKEN: token } = process.env
  const api = process.env.GITHUB_API_URL ?? 'https://api.github.com'
  const read = async (path) => {
    const res = await fetch(`${api}/repos/${repo}/pulls/${number}${path}`, {
      headers: { authorization: `Bearer ${token}`, accept: 'application/vnd.github+json' },
    })
    if (!res.ok) throw new Error(`GitHub answered ${res.status} for pull request ${number}${path}`)
    return res.json()
  }

  const pull = await read('')
  if (pull.user.login === 'dependabot[bot]') return console.log('An update by Dependabot: CI is its evidence.')
  if (pull.labels.some((label) => label.name === WAIVER))
    return console.log(`::notice::The label ${WAIVER} is set: a person decided that this needs no evidence.`)

  const files = []
  for (let page = 1; ; page++) {
    const batch = await read(`/files?per_page=100&page=${page}`)
    files.push(...batch)
    if (batch.length < 100) break
  }

  const { problems, pictures } = check({ body: pull.body, files })
  problems.push(...(await Promise.all(pictures.map((p) => pictureProblem(p)))).filter(Boolean))
  if (problems.length === 0) return console.log('The description shows evidence for this change.')

  for (const problem of problems) console.log(`::error::${problem}`)
  const help = `${process.env.GITHUB_SERVER_URL ?? 'https://github.com'}/${repo}/blob/main/CONTRIBUTING.md#evidence`
  const summary = ['### This pull request needs evidence', '', ...problems.map((p) => `- ${p}`), '']
  summary.push(`Edit the description and this check runs again. [What it looks for](${help})`, '')
  if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, summary.join('\n'))
  process.exitCode = 1
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) await main()

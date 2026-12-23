// Where a link of a Markdown file may go: out to the web, or to another file of the same folder.

export type LinkTarget = { url: string } | { file: string } | undefined;

/** The path `href` names from the folder of `from`; undefined when it leaves the top folder. */
function join(from: string, href: string): string | undefined {
  const parts = href.startsWith('/') ? [] : from.split('/').slice(0, -1);
  for (const part of href.split('/')) {
    if (part === '' || part === '.') continue;
    if (part !== '..') parts.push(part);
    else if (parts.pop() === undefined) return undefined;
  }
  return parts.join('/');
}

function decode(value: string) {
  try {
    return decodeURIComponent(value);
  } catch {
    return value;
  }
}

export function linkTarget(href: string | undefined, from: string, files: Set<string>): LinkTarget {
  if (!href) return undefined;
  if (/^https?:\/\//i.test(href)) return { url: href };
  // Every other scheme, and an anchor within the page, leads nowhere here.
  if (/^([a-z][a-z0-9+.-]*:|#|\/\/)/i.test(href)) return undefined;
  const path = join(from, decode(href.split(/[?#]/)[0]!));
  return path && files.has(path) ? { file: path } : undefined;
}

/** A file's text without its frontmatter, which the page shows on its own. */
export function withoutFrontmatter(content: string): string {
  return content.replace(/^---\r?\n[\s\S]*?\r?\n---\r?\n?/, '').trimStart();
}

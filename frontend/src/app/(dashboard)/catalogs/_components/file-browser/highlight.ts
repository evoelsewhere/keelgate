/**
 * A small tokenizer for the code view. It marks comments, strings, keywords and numbers, and
 * nothing else; it is presentation, never a parser. Every rule consumes what it starts, so a file
 * is read in one pass.
 */

export type TokenKind = 'comment' | 'string' | 'keyword' | 'number';

export interface Token {
  text: string;
  kind?: TokenKind;
}

/** Longer files are drawn plain: the colors are not worth the nodes. */
export const HIGHLIGHT_LINE_LIMIT = 3000;

interface Language {
  rules: [TokenKind, RegExp][];
  keywords: Set<string>;
}

const words = (list: string) => new Set(list.split(' '));

const DOUBLE = /"(?:[^"\\\n]|\\.)*"?/y;
const SINGLE = /'(?:[^'\\\n]|\\.)*'?/y;
const HASH = /(?<![^\s])#[^\n]*/y;
const SLASHES = /\/\/[^\n]*/y;
const BLOCK = /\/\*[\s\S]*?(?:\*\/|$)/y;
const NUMBER = /\b\d[\w.]*/y;
const WORD = /[A-Za-z_@][\w-]*/y;

const C_LIKE: Language['rules'] = [
  ['comment', SLASHES],
  ['comment', BLOCK],
  ['string', DOUBLE],
  ['string', SINGLE],
  ['string', /`(?:[^`\\]|\\[\s\S])*`?/y],
  ['number', NUMBER],
];

const HASH_LIKE: Language['rules'] = [
  ['comment', HASH],
  ['string', DOUBLE],
  ['string', SINGLE],
  ['number', NUMBER],
];

const SCRIPT_WORDS =
  'as async await break case catch class const continue default delete do else enum export extends false finally for from function if implements import in instanceof interface let new null of return static super switch this throw true try type typeof undefined var void while yield';

const LANGUAGES: Record<string, Language> = {
  sh: {
    rules: HASH_LIKE,
    keywords: words(
      'case do done elif else esac exit export fi for function if in local read return set shift then trap unset until while',
    ),
  },
  python: {
    rules: [['string', /("""|''')[\s\S]*?(?:\1|$)/y], ...HASH_LIKE],
    keywords: words(
      'False None True and as assert async await break class continue def del elif else except finally for from global if import in is lambda nonlocal not or pass raise return try while with yield',
    ),
  },
  script: { rules: C_LIKE, keywords: words(SCRIPT_WORDS) },
  go: {
    rules: C_LIKE,
    keywords: words(
      'break case chan const continue default defer else fallthrough false for func go goto if import interface map nil package range return select struct switch true type var',
    ),
  },
  json: {
    rules: [
      ['keyword', /"(?:[^"\\\n]|\\.)*"(?=\s*:)/y],
      ['string', DOUBLE],
      ['comment', SLASHES],
      ['number', /-?\b\d[\w.+-]*/y],
    ],
    keywords: words('true false null'),
  },
  yaml: {
    rules: [['keyword', /(?<=^[ \t-]*)[\w.$/-]+(?=:(?:\s|$))/my], ...HASH_LIKE],
    keywords: words('true false null yes no'),
  },
  toml: {
    rules: [['keyword', /(?<=^[ \t]*)(?:\[[^\]\n]*\]|[\w.-]+(?=\s*=))/my], ...HASH_LIKE],
    keywords: words('true false'),
  },
  html: {
    rules: [
      ['comment', /<!--[\s\S]*?(?:-->|$)/y],
      ['keyword', /<\/?[A-Za-z][\w:-]*|\/?>/y],
      ['string', /"[^"]*"?/y],
    ],
    keywords: new Set(),
  },
  css: {
    rules: [
      ['comment', BLOCK],
      ['string', DOUBLE],
      ['string', SINGLE],
      ['keyword', /@[\w-]+|[\w-]+(?=\s*:[^{\n]*[;}])/y],
      ['number', /#[0-9a-fA-F]{3,8}\b|\b\d[\w.%]*/y],
    ],
    keywords: new Set(),
  },
  markdown: {
    rules: [
      ['keyword', /(?<=^)#{1,6} [^\n]*/my],
      ['string', /`[^`\n]*`?/y],
      ['comment', /<!--[\s\S]*?(?:-->|$)/y],
    ],
    keywords: new Set(),
  },
};

const EXTENSIONS: Record<string, string> = {
  sh: 'sh',
  bash: 'sh',
  zsh: 'sh',
  py: 'python',
  js: 'script',
  jsx: 'script',
  mjs: 'script',
  cjs: 'script',
  ts: 'script',
  tsx: 'script',
  go: 'go',
  json: 'json',
  yaml: 'yaml',
  yml: 'yaml',
  toml: 'toml',
  html: 'html',
  xml: 'html',
  xsd: 'html',
  svg: 'html',
  css: 'css',
  md: 'markdown',
  mdc: 'markdown',
  markdown: 'markdown',
};

/** The language of a file by its extension, else by the interpreter its first line names. */
export function languageOf(path: string, content = ''): string | undefined {
  const name = path.slice(path.lastIndexOf('/') + 1);
  const dot = name.lastIndexOf('.');
  const known = dot >= 0 ? EXTENSIONS[name.slice(dot + 1).toLowerCase()] : undefined;
  if (known) return known;
  const shebang = /^#!.*?\b(sh|bash|zsh|python|node)\d?\b/.exec(content)?.[1];
  if (!shebang) return undefined;
  return shebang === 'python' ? 'python' : shebang === 'node' ? 'script' : 'sh';
}

function scan(source: string, language: Language): Token[] {
  const tokens: Token[] = [];
  let plain = 0;
  let i = 0;
  const push = (end: number, kind: TokenKind) => {
    if (i > plain) tokens.push({ text: source.slice(plain, i) });
    tokens.push({ text: source.slice(i, end), kind });
    plain = i = end;
  };
  outer: while (i < source.length) {
    for (const [kind, rule] of language.rules) {
      rule.lastIndex = i;
      if (rule.test(source) && rule.lastIndex > i) {
        push(rule.lastIndex, kind);
        continue outer;
      }
    }
    WORD.lastIndex = i;
    if (WORD.test(source)) {
      const end = WORD.lastIndex;
      if (language.keywords.has(source.slice(i, end))) push(end, 'keyword');
      else i = end;
      continue;
    }
    i += 1;
  }
  if (source.length > plain) tokens.push({ text: source.slice(plain) });
  return tokens;
}

/** The tokens of each line. A string or comment over several lines keeps its kind on each. */
export function highlight(source: string, language: string | undefined): Token[][] {
  const lines = source.split('\n');
  const rules = language ? LANGUAGES[language] : undefined;
  if (!rules || lines.length > HIGHLIGHT_LINE_LIMIT) {
    return lines.map((text) => [{ text }]);
  }
  const out: Token[][] = [[]];
  for (const token of scan(source, rules)) {
    token.text.split('\n').forEach((text, i) => {
      if (i > 0) out.push([]);
      if (text) out.at(-1)!.push({ ...token, text });
    });
  }
  return out;
}

'use client';

/**
 * @tier 2 — shared by agents and skills (D66).
 *
 * Renders markdown instructions in Hades text, with the numbers of ordered lists drawn in React.
 */

import { Children, createContext, isValidElement, useContext } from 'react';
import type { ElementType, ReactNode } from 'react';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import type { Components, Options } from 'react-markdown';
import {
  Anchor,
  Card,
  CardContent,
  Code,
  Heading,
  List,
  ListItem,
  Separator,
  Stack,
  Text,
} from '@keelgate/hades';

/** Line height of preformatted text, shared by the Raw view and code blocks. */
export const CODE_LINE_HEIGHT = 1.6;

// Set for a long text that is the page's own content: larger, with more air between its lines.
const Reading = createContext(false);
const useProse = () =>
  useContext(Reading)
    ? ({ size: 'body', style: { lineHeight: 1.65 } } as const)
    : ({ size: 'supporting' } as const);

// The position of the list item being drawn inside an ordered list, 0 outside one.
const ItemNumber = createContext(0);

/** The text of a rendered node, for a code block whose lines must keep their whitespace. */
function textOf(node: ReactNode): string {
  if (typeof node === 'string') return node;
  if (Array.isArray(node)) return node.map(textOf).join('');
  return isValidElement<{ children?: ReactNode }>(node) ? textOf(node.props.children) : '';
}

function P({ children }: { children?: ReactNode }) {
  return <Text {...useProse()}>{children}</Text>;
}

function Strong({ children }: { children?: ReactNode }) {
  return (
    <Text as="span" size={useProse().size} weight="heavy">
      {children}
    </Text>
  );
}

function Em({ children }: { children?: ReactNode }) {
  return (
    <Text as="span" size={useProse().size} style={{ fontStyle: 'italic' }}>
      {children}
    </Text>
  );
}

function Ul({ children }: { children?: ReactNode }) {
  return (
    <ItemNumber.Provider value={0}>
      <List gap="tight">{children}</List>
    </ItemNumber.Provider>
  );
}

function Ol({ children }: { children?: ReactNode }) {
  const items = Children.toArray(children).filter(isValidElement);
  return (
    <List ordered gap="tight">
      {items.map((item, i) => (
        <ItemNumber.Provider key={i} value={i + 1}>
          {item}
        </ItemNumber.Provider>
      ))}
    </List>
  );
}

function CodeBlock({ children }: { children?: ReactNode }) {
  return (
    <Card subtle>
      <CardContent padded compact>
        <Text mono size="caption" preserveWhitespace style={{ lineHeight: CODE_LINE_HEIGHT }}>
          {textOf(children).replace(/\n$/, '')}
        </Text>
      </CardContent>
    </Card>
  );
}

function Quote({ children }: { children?: ReactNode }) {
  return (
    <Stack paddingInline="cozy" gap="snug" style={{ borderLeft: '2px solid var(--color-border)' }}>
      {children}
    </Stack>
  );
}

function Rule() {
  return <Separator />;
}

function H1({ children }: { children?: ReactNode }) {
  return (
    <Stack paddingTop="snug">
      <Heading variant="label">{children}</Heading>
    </Stack>
  );
}

function H3({ children }: { children?: ReactNode }) {
  return (
    <Stack paddingTop="tight">
      <Text size="supporting" weight="emphasis" color="muted">
        {children}
      </Text>
    </Stack>
  );
}

function H4({ children }: { children?: ReactNode }) {
  return (
    <Text size="supporting" weight="emphasis" color="muted">
      {children}
    </Text>
  );
}

// Block renderers: inside a list item they sit beside its text, never inside the Text paragraph.
const BLOCKS: ElementType[] = [Ul, Ol, P, CodeBlock, Quote, Rule, H1, H3, H4];

/** A list item: a marker, its own text, and any nested block beneath. */
function Li({ children }: { children?: ReactNode }) {
  const number = useContext(ItemNumber);
  const prose = useProse();
  const parts = Children.toArray(children);
  const isBlock = (c: ReactNode) => isValidElement(c) && BLOCKS.includes(c.type as ElementType);
  const inline = parts.filter((c) => !isBlock(c));
  const blocks = parts.filter(isBlock);
  return (
    <ListItem>
      <Stack direction="horizontal" align="start" gap="snug">
        <Text {...prose} color="subtle" tabular>
          {number > 0 ? `${number}.` : '•'}
        </Text>
        <Stack grow minWidth="none" gap="tight" align="stretch">
          {inline.length > 0 && <Text {...prose}>{inline}</Text>}
          {blocks}
        </Stack>
      </Stack>
    </ListItem>
  );
}

const COMPONENTS: Components = {
  h1: H1,
  h2: H1,
  h3: H3,
  h4: H4,
  p: P,
  strong: Strong,
  em: Em,
  a: ({ children, href, title }) => (
    <Anchor href={href} title={title} target="_blank" rel="noopener noreferrer">
      {children}
    </Anchor>
  ),
  code: ({ children }) => <Code variant="inline">{children}</Code>,
  pre: CodeBlock,
  ul: Ul,
  ol: Ol,
  li: Li,
  blockquote: Quote,
  hr: Rule,
};

// ── A mark after the last word ───────────────────────────────────────────────

/** A node of the tree the markdown becomes, as far as the plugin reads it. */
interface HtmlNode {
  type: string;
  tagName?: string;
  value?: string;
  properties?: Record<string, unknown>;
  children?: HtmlNode[];
}

const TAIL = 'x-tail';
/** The blocks that hold words or other blocks. Code and rules hold no mark. */
const HOLDS_WORDS = new Set(['p', 'ul', 'ol', 'li', 'blockquote', 'h1', 'h2', 'h3', 'h4']);

/** Puts an `x-tail` element after the last word, inside the paragraph or list item it stands in. */
function markTail() {
  return (root: HtmlNode) => {
    let at: HtmlNode | undefined;
    let next: HtmlNode | undefined = root;
    while (next) {
      at = next;
      const last: HtmlNode | undefined = at.children
        ?.filter((n) => n.type !== 'text' || n.value?.trim())
        .at(-1);
      next = last?.tagName && HOLDS_WORDS.has(last.tagName) ? last : undefined;
    }
    if (!at || at === root) return;
    // The line break after the last word would put the mark after a space.
    at.children = at.children?.filter((n, i, all) => i < all.length - 1 || n.value?.trim() !== '');
    at.children?.push({ type: 'element', tagName: TAIL, properties: {}, children: [] });
  };
}

const TAIL_PLUGINS: Options['rehypePlugins'] = [markTail];

interface InstructionsMarkdownProps {
  content: string;
  /** Drawn right after the last word, such as a cursor while the text is being written. */
  tail?: ReactNode;
  /** Renderers for a place that treats links or images its own way. */
  overrides?: Components;
  /** Sets it for reading, for a text that is what the page is about. */
  reading?: boolean;
}

export function InstructionsMarkdown({
  content,
  overrides,
  tail,
  reading = false,
}: InstructionsMarkdownProps) {
  const components: Components = overrides ? { ...COMPONENTS, ...overrides } : COMPONENTS;
  return (
    <Reading.Provider value={reading}>
      <Stack gap={reading ? 'comfortable' : 'snug'} align="stretch">
        <ReactMarkdown
          remarkPlugins={[remarkGfm]}
          {...(tail
            ? {
                rehypePlugins: TAIL_PLUGINS,
                components: { ...components, [TAIL]: () => tail } as Components,
              }
            : { components })}
        >
          {content}
        </ReactMarkdown>
      </Stack>
    </Reading.Provider>
  );
}

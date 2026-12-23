'use client';

/**
 * @tier 3 — catalogs-scoped. A Markdown file of a skill or plugin, drawn. Its text is someone
 * else's: nothing in it loads by itself, and a link goes to the web or to a file beside it.
 */

import type { ReactNode } from 'react';
import type { Components } from 'react-markdown';
import { Anchor, Stack, Text } from '@keelgate/hades';
import { InstructionsMarkdown } from '@keelgate/components';
import { linkTarget, withoutFrontmatter } from './markdown';

interface MarkdownViewProps {
  path: string;
  content: string;
  files: Set<string>;
  onOpen: (path: string) => void;
}

export function MarkdownView({ path, content, files, onOpen }: MarkdownViewProps) {
  function link(href: string | undefined, children: ReactNode) {
    const target = linkTarget(href, path, files);
    if (!target) return <>{children}</>;
    if ('url' in target) {
      return (
        <Anchor href={target.url} target="_blank" rel="noopener noreferrer">
          {children}
        </Anchor>
      );
    }
    return (
      <Anchor
        href={`?file=${encodeURIComponent(target.file)}`}
        onClick={(event) => {
          event.preventDefault();
          onOpen(target.file);
        }}
      >
        {children}
      </Anchor>
    );
  }
  const overrides: Components = {
    a: ({ href, children }) => link(href, children),
    // A picture from the web would tell its host who reads the page.
    img: ({ src, alt }) =>
      link(typeof src === 'string' ? src : undefined, `Image: ${alt || 'no description'}`),
  };
  const body = withoutFrontmatter(content);
  return (
    <Stack paddingInline="comfortable" paddingBlock="cozy" maxWidth="prose">
      {body ? (
        <InstructionsMarkdown content={body} overrides={overrides} />
      ) : (
        <Text size="supporting" color="muted">
          Nothing below the frontmatter.
        </Text>
      )}
    </Stack>
  );
}

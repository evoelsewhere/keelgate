/** @tier 1 — Zero keelgate domain knowledge. A tag inside a sentence: the words with a faint fill. */

import * as React from 'react';
import { cn } from '../../utils';
import { Icon, type IconName } from '../icon';

/** The look of a tag, in the field and in a sent message. No border: it is text, not a button. */
export const TAG_CLASS = 'rounded-sm bg-foreground/[0.07] px-1 text-foreground break-words';
export const TAG_INVALID_CLASS =
  'bg-status-error/15 text-status-error underline decoration-wavy underline-offset-4';

export interface MentionChipProps {
  label: string;
  icon?: IconName | undefined;
  /** Makes the tag a link. */
  asChild?: React.ReactElement<React.HTMLAttributes<HTMLElement>> | undefined;
  title?: string | undefined;
  className?: never;
}

/**
 * A tag of a sent message. With `asChild` the given element, such as a link, becomes the tag.
 *
 * ```tsx
 * <MentionChip label="code-review" icon="book-open" />
 * <MentionChip label="web-app#218" asChild={<a href={url} />} />
 * ```
 */
export function MentionChip({ label, icon, asChild, title }: MentionChipProps) {
  const content = (
    <>
      {icon && (
        <span className="mr-1 inline-block align-[-1px]">
          <Icon name={icon} size="2xs" color="muted" label="" />
        </span>
      )}
      {/* The "@" stays in the text, for copying and for a screen reader. */}
      <span className={icon ? 'sr-only' : undefined}>@</span>
      {label}
    </>
  );
  const props = {
    'data-slot': 'mention-chip',
    title,
    className: cn(
      TAG_CLASS,
      asChild &&
        'underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-accent',
    ),
  };
  return asChild ? React.cloneElement(asChild, props, content) : <span {...props}>{content}</span>;
}

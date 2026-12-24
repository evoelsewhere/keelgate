import Link from 'next/link';
import type { ComponentPropsWithoutRef } from 'react';

type NewTabLinkProps = Omit<
  ComponentPropsWithoutRef<typeof Link>,
  'target' | 'rel' | 'prefetch' | 'href'
> & { href: string };

/**
 * NewTabLink
 *
 * A link that opens beside the page a person is on, with the safe `rel` set. It has no look of its
 * own: put it in a `Button asChild` or a `Badge asChild`. Use it for an address that is only known
 * while the page runs, such as a run or a repository; for a fixed external address use
 * `ExternalLink`, which checks it against the registry.
 *
 * ```tsx
 * <Button asChild variant="ghost" size="xs">
 *   <NewTabLink href={APP_ROUTES.agents.run(slug, id)}>Open run</NewTabLink>
 * </Button>
 * ```
 */
export function NewTabLink(props: NewTabLinkProps) {
  return <Link {...props} prefetch={false} target="_blank" rel="noopener noreferrer" />;
}

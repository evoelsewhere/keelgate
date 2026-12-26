/**
 * @tier 3: factories-owned, with one more consumer: the agents pages, which say where an agent comes
 * from. It stays here because it leads to a factory and knows nothing of agents.
 */
import Link from 'next/link';
import { Badge, Icon, Stack, Text } from '@keelgate/hades';
import { ManagedInGitBadge } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { FactoryRef } from '../_hooks/use-factories';

export interface OriginBadgeProps {
  /** The factory the item came from, when it is known. */
  factory: FactoryRef | undefined;
  repository?: string | undefined;
}

/** Leads to the factory of an item that is managed in git. Without a factory it names the repository. */
export function OriginBadge({ factory, repository }: OriginBadgeProps) {
  if (!factory) return <ManagedInGitBadge {...(repository && { repository })} />;
  return (
    // The rows and cards that hold it open the agent on a click or a key.
    <Stack
      align="start"
      minWidth="none"
      onClick={(e) => e.stopPropagation()}
      onKeyDown={(e) => e.stopPropagation()}
    >
      <Badge asChild interactive variant="secondary" size="sm">
        <Link
          href={APP_ROUTES.factories.detail(factory.id)}
          title={repository ? `Managed by ${repository}` : undefined}
          aria-label={`Factory ${factory.name}`}
          style={{ maxWidth: '100%', textDecoration: 'none' }}
        >
          <Icon name="place-factories" size="2xs" label="" />
          <Text as="span" size="caption" truncate>
            {factory.name}
          </Text>
        </Link>
      </Badge>
    </Stack>
  );
}

'use client';

/** @tier 3: factories-scoped. What a row of the list can do: sync the factory, and a menu with the rest. */

import Link from 'next/link';
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Icon,
  Stack,
} from '@keelgate/hades';
import { PermissionHint } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { Factory } from '@keelgate/shared/api';

export interface FactoryRowActionsProps {
  factory: Factory;
  canWrite: boolean;
  /** The factory is being synced. */
  busy: boolean;
  onSync: (factory: Factory) => void;
}

export function FactoryRowActions({ factory, canWrite, busy, onSync }: FactoryRowActionsProps) {
  return (
    // A press here, or in the menu it opens, must not also open the row.
    <Stack
      direction="horizontal"
      grow
      justify="end"
      gap="tight"
      onClick={(e) => e.stopPropagation()}
    >
      {factory.import && (
        <PermissionHint allowed={canWrite} action="sync factories">
          <Button
            variant="ghost"
            size="icon-sm"
            disabled={!canWrite || busy}
            aria-label={`Sync ${factory.name} now`}
            {...(canWrite && { title: busy ? 'Syncing' : 'Sync now' })}
            onClick={() => onSync(factory)}
          >
            <Icon name="refresh-cw" size="2xs" label="" spin={busy} />
          </Button>
        </PermissionHint>
      )}
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon-sm" aria-label={`More actions for ${factory.name}`}>
            <Icon name="more-horizontal" size="2xs" label="" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem asChild>
            <Link href={APP_ROUTES.factories.detail(factory.id)}>Open</Link>
          </DropdownMenuItem>
          <DropdownMenuItem asChild>
            <Link href={`${APP_ROUTES.factories.detail(factory.id)}?tab=tickets`}>Tickets</Link>
          </DropdownMenuItem>
          <DropdownMenuItem asChild>
            <Link href={`${APP_ROUTES.factories.detail(factory.id)}?tab=agents`}>Agents</Link>
          </DropdownMenuItem>
          <DropdownMenuItem asChild>
            <Link href={`${APP_ROUTES.factories.detail(factory.id)}?tab=triggers`}>Triggers</Link>
          </DropdownMenuItem>
          {factory.import && (
            <DropdownMenuItem asChild>
              <Link href={`${APP_ROUTES.factories.detail(factory.id)}?tab=repository`}>
                Repository
              </Link>
            </DropdownMenuItem>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
    </Stack>
  );
}

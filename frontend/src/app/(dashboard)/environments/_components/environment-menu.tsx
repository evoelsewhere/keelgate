'use client';

/** @tier 3 — environments-scoped. The menu of one environment's row. */

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Icon,
  Stack,
  useCopy,
} from '@keelgate/hades';
import type { EnvironmentRow } from '../_types';

export interface EnvironmentMenuProps {
  environment: EnvironmentRow;
  /** Whether the person may edit and delete; without it they may only view. */
  canWrite: boolean;
  /** Managed in git, so there is nothing to edit or delete here. */
  readOnly: boolean;
  onView: (environment: EnvironmentRow) => void;
  onEdit: (environment: EnvironmentRow) => void;
  onDelete: (environment: EnvironmentRow) => void;
}

export function EnvironmentMenu({
  environment,
  canWrite,
  readOnly,
  onView,
  onEdit,
  onDelete,
}: EnvironmentMenuProps) {
  const { status, copy } = useCopy(environment.slug);
  return (
    // A press here, or in the menu it opens, must not also open the row.
    <Stack onClick={(e) => e.stopPropagation()}>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon-sm" aria-label={`Actions for ${environment.name}`}>
            <Icon name="more-horizontal" size="2xs" label="" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          {readOnly || !canWrite ? (
            <DropdownMenuItem onSelect={() => onView(environment)}>View</DropdownMenuItem>
          ) : (
            <DropdownMenuItem onSelect={() => onEdit(environment)}>Edit</DropdownMenuItem>
          )}
          {/* The menu stays open to say what happened. */}
          <DropdownMenuItem
            onSelect={(e) => {
              e.preventDefault();
              void copy();
            }}
          >
            {status === 'copied' ? 'Copied' : status === 'failed' ? 'Could not copy' : 'Copy slug'}
          </DropdownMenuItem>
          {!readOnly && canWrite && (
            <DropdownMenuItem onSelect={() => onDelete(environment)}>Delete</DropdownMenuItem>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
    </Stack>
  );
}

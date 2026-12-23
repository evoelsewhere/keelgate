'use client';

/**
 * @tier 3 — policy-scoped. Why a role cannot be changed here, and the menu of one role, which says
 * it where the actions would be.
 */

import {
  Alert,
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Icon,
  Stack,
  Text,
} from '@keelgate/hades';
import { ManagedInGitNotice } from '@keelgate/components';
import { isDeclared } from '@keelgate/lib/declarative';
import type { RoleEntry } from '../_types';

export type RoleLock = 'reserved' | 'declared' | 'locked' | 'permission';

export function roleLock(
  role: RoleEntry,
  { locked, canWrite }: { locked: boolean; canWrite: boolean },
): RoleLock | null {
  if (role.reserved === true) return 'reserved';
  if (isDeclared(role)) return 'declared';
  if (locked) return 'locked';
  return canWrite ? null : 'permission';
}

const REASONS: Record<RoleLock, string> = {
  reserved: 'The platform maintains this role, so it cannot be changed or deleted.',
  declared: 'Managed in git. Change it in the repository.',
  locked: 'Roles in this tenant are managed in git.',
  permission: 'Changing roles needs platform:roles:write.',
};

/** The reason in full, above a role's facts. */
export function RoleLockNotice({ role, lock }: { role: RoleEntry; lock: RoleLock }) {
  if (lock === 'declared') return <ManagedInGitNotice declared repository={role.repository} />;
  return (
    <Alert variant="info" role="note">
      <Text size="supporting">{REASONS[lock]}</Text>
    </Alert>
  );
}

export interface RoleActions {
  onView: (role: RoleEntry) => void;
  onEdit: (role: RoleEntry) => void;
  onDelete: (role: RoleEntry) => void;
}

export function RoleMenu({
  role,
  lock,
  onView,
  onEdit,
  onDelete,
}: RoleActions & { role: RoleEntry; lock: RoleLock | null }) {
  // A missing permission leaves the actions in place, disabled; the others have none to offer.
  const offered = lock === null || lock === 'permission';
  return (
    // A press here, or in the menu it opens, must not also open the row.
    <Stack onClick={(e) => e.stopPropagation()}>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon-sm" aria-label={`Actions for ${role.role}`}>
            <Icon name="more-horizontal" size="2xs" label="" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem onSelect={() => onView(role)}>View</DropdownMenuItem>
          {offered && (
            <>
              <DropdownMenuItem disabled={lock !== null} onSelect={() => onEdit(role)}>
                Edit
              </DropdownMenuItem>
              <DropdownMenuItem disabled={lock !== null} onSelect={() => onDelete(role)}>
                Delete
              </DropdownMenuItem>
            </>
          )}
          {lock !== null && (
            <Stack padding="cozy" style={{ maxWidth: '16rem' }}>
              <Text size="caption" color="muted">
                {REASONS[lock]}
              </Text>
            </Stack>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
    </Stack>
  );
}

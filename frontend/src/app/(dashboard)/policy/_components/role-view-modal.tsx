'use client';

/** @tier 3 — policy-scoped. One role in full: its facts and every scope, with why it is read-only. */

import {
  Button,
  FactList,
  Modal,
  ModalBody,
  ModalColumns,
  ModalFooter,
  ModalHeader,
  Stack,
} from '@keelgate/hades';
import { LocalTime, useIsWide } from '@keelgate/components';
import type { RoleEntry } from '../_types';
import { roleBudgetWords } from '../_utils/scope-groups';
import { RoleLockNotice, type RoleLock } from './role-lock';
import { ScopeGroups } from './scope-groups';

export function RoleViewModal({
  role,
  lock,
  onEdit,
  onDelete,
  onClose,
}: {
  role: RoleEntry;
  lock: RoleLock | null;
  onEdit: () => void;
  onDelete: () => void;
  onClose: () => void;
}) {
  const wide = useIsWide();
  const budget = roleBudgetWords(role.budget);
  return (
    <Modal open onClose={onClose} size="wide">
      <ModalHeader title={role.role} description="Role" />
      <ModalBody constrained>
        {/* What the role is stands beside what it may do. */}
        <ModalColumns>
          <Stack gap="comfortable" minWidth="none">
            {lock !== null && <RoleLockNotice role={role} lock={lock} />}
            <FactList
              stacked={!wide}
              facts={[
                {
                  label: 'Budget',
                  value: budget ? `${budget.amount}, ${budget.applies.toLowerCase()}` : 'None',
                },
                ...(role.created_at
                  ? [{ label: 'Created', value: <LocalTime at={role.created_at} /> }]
                  : []),
              ]}
            />
          </Stack>
          <ScopeGroups scopes={role.scopes ?? []} />
        </ModalColumns>
      </ModalBody>
      <ModalFooter>
        <Button variant="outline" size="sm" responsiveSize="lg" onClick={onClose}>
          Close
        </Button>
        {lock === null && (
          <>
            <Button variant="outline" size="sm" responsiveSize="lg" onClick={onDelete}>
              Delete
            </Button>
            <Button size="sm" responsiveSize="lg" onClick={onEdit}>
              Edit
            </Button>
          </>
        )}
      </ModalFooter>
    </Modal>
  );
}

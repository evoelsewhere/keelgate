/**
 * @tier 3 — policy-scoped. One grant in full: who it is for, its budget and every scope, with where
 * it is changed when it is not changed here.
 * @promote-to-tier-2 if: another feature needs to show a grant.
 */
'use client';

import {
  Alert,
  Button,
  FactList,
  Modal,
  ModalBody,
  ModalColumns,
  ModalFooter,
  ModalHeader,
  Stack,
  Text,
} from '@keelgate/hades';
import { LocalTime, principalLabel, useIsWide } from '@keelgate/components';
import type { Grant } from '../_types';
import type { GrantIdentity, GrantSource } from '../_utils/grant-identity';
import { grantName } from '../_utils/grant-identity';
import { isGrantEditable } from '../_utils/grant-owner';
import { CHANGED_AT, grantBudgetLines } from '../_utils/grant-words';
import { GrantOwnerLink } from './grant-owner-link';
import { ScopeGroups } from './scope-groups';

export function GrantDetailModal({
  grant,
  identity,
  source,
  canRevoke = false,
  canBudget = false,
  onEditBudget,
  onRevoke,
  onClose,
}: {
  grant: Grant;
  identity: GrantIdentity;
  /** The trigger source behind the grant's principal, when it is one. */
  source?: GrantSource;
  canRevoke?: boolean;
  canBudget?: boolean;
  onEditBudget?: () => void;
  onRevoke?: () => void;
  onClose: () => void;
}) {
  const wide = useIsWide();
  const person = isGrantEditable(grant);
  const budget = grantBudgetLines(grant.budget);
  // A key is its owner's, and an administrator can still revoke it from here.
  const key = grant.principal_type === 'PAT';
  const missing = [
    ...(canRevoke ? [] : ['Revoking needs platform:grants:write.']),
    ...(canBudget ? [] : ['Changing the budget needs platform:budgets:write.']),
  ];

  return (
    <Modal open onClose={onClose} size="wide">
      <ModalHeader
        title={grantName(grant, identity).name}
        description={principalLabel(grant.principal_type)}
      />
      <ModalBody constrained>
        <Stack gap="comfortable" minWidth="none">
          {grant.principal_type !== 'HUMAN' && (
            <Alert variant="info" role="note">
              <Stack gap="tight" align="start">
                <Text size="supporting">{CHANGED_AT[grant.principal_type]}</Text>
                <GrantOwnerLink grant={grant} source={source} />
              </Stack>
            </Alert>
          )}
          {person && missing.length > 0 && (
            <Alert variant="info" role="note">
              <Text size="supporting">{missing.join(' ')}</Text>
            </Alert>
          )}
          <ModalColumns>
            <FactList
              stacked={!wide}
              facts={[
                ...(identity.email ? [{ label: 'Email', value: identity.email }] : []),
                ...(identity.ownerName
                  ? [
                      {
                        label: 'Owner',
                        value: identity.ownerEmail
                          ? `${identity.ownerName}, ${identity.ownerEmail}`
                          : identity.ownerName,
                      },
                    ]
                  : []),
                {
                  label: 'Principal ID',
                  value: grant.principal_id,
                  mono: true,
                  copy: grant.principal_id,
                },
                {
                  label: 'Budget',
                  value:
                    budget.length === 0 ? (
                      'None'
                    ) : (
                      <Stack gap="none">
                        {budget.map((line) => (
                          <Text key={line} size="supporting">
                            {line}
                          </Text>
                        ))}
                      </Stack>
                    ),
                },
                { label: 'Created', value: <LocalTime at={grant.created_at} /> },
              ]}
            />
            <ScopeGroups scopes={grant.scopes} />
          </ModalColumns>
        </Stack>
      </ModalBody>
      <ModalFooter>
        <Button variant="outline" size="sm" responsiveSize="lg" onClick={onClose}>
          Close
        </Button>
        {key && (
          <Button
            variant="outline"
            size="sm"
            responsiveSize="lg"
            disabled={!canRevoke}
            onClick={onRevoke}
          >
            Revoke key
          </Button>
        )}
        {person && (
          <>
            <Button
              variant="outline"
              size="sm"
              responsiveSize="lg"
              disabled={!canRevoke}
              onClick={onRevoke}
            >
              Revoke
            </Button>
            <Button size="sm" responsiveSize="lg" disabled={!canBudget} onClick={onEditBudget}>
              Edit budget
            </Button>
          </>
        )}
      </ModalFooter>
    </Modal>
  );
}

'use client';

/** @tier 3: factories-scoped. The fields that choose a GitHub connection, a repository and a branch. */

import { FormField, NativeSelect, Stack } from '@keelgate/hades';
import type { RepositoryChoice } from '../../_hooks/use-repository-choice';

export interface RepositoryFieldsProps {
  choice: RepositoryChoice;
  /** Says of a repository in the list what it has to be. */
  hint: string;
  /** Offers the default branch by that name, whatever it is later. Without it a branch is always named. */
  followDefault?: boolean;
}

const NO_REPOSITORY = 'You may read no repository through this connection.';

export function RepositoryFields({ choice, hint, followDefault = false }: RepositoryFieldsProps) {
  const { connections, repositories, repository, branches } = choice;
  return (
    <Stack gap="cozy">
      <FormField label="GitHub connection">
        <NativeSelect
          value={choice.connection}
          onChange={(e) => choice.chooseConnection(e.target.value)}
        >
          {connections?.map((name) => (
            <option key={name} value={name}>
              {name}
            </option>
          ))}
        </NativeSelect>
      </FormField>
      <FormField
        label="Repository"
        hint={
          repositories === null
            ? 'Reading the list…'
            : repositories.length === 0
              ? NO_REPOSITORY
              : hint
        }
      >
        <NativeSelect value={repository} onChange={(e) => choice.chooseRepository(e.target.value)}>
          <option value="">Choose a repository</option>
          {repositories?.map((name) => (
            <option key={name} value={name}>
              {name}
            </option>
          ))}
        </NativeSelect>
      </FormField>
      <FormField
        label="Branch"
        {...(repository && branches === null && { hint: 'Reading the branches…' })}
      >
        <NativeSelect
          value={choice.branch || (followDefault ? '' : (branches?.default ?? ''))}
          disabled={!repository || branches === null}
          onChange={(e) => choice.setBranch(e.target.value)}
        >
          {followDefault ? (
            <option value="">
              {branches?.default ? `Default (${branches.default})` : 'Default branch'}
            </option>
          ) : (
            !branches?.default && <option value="">Choose a branch</option>
          )}
          {branches?.branches.map((name) => (
            <option key={name} value={name}>
              {name}
            </option>
          ))}
        </NativeSelect>
      </FormField>
    </Stack>
  );
}

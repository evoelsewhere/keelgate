'use client';

/**
 * @tier 3 — environments-scoped. "Suggest from a repository" (US-007) in the Start and Software
 * steps of the wizard.
 */

import { useState } from 'react';
import { Button, Icon, Stack } from '@keelgate/hades';
import { useIsDesktop } from '@keelgate/components';
import type { SoftwareSelection } from '@keelgate/shared/api';
import { SuggestDialog } from './suggest-dialog';

/** What a suggestion fills in. A part left out stays as it is. */
export interface RepositorySuggestion {
  sandboxImage?: string;
  software?: SoftwareSelection[];
  size?: 'small' | 'medium' | 'large' | 'x-large';
}

export interface SuggestFromRepositoryProps {
  onApply: (suggestion: RepositorySuggestion) => void;
}

export function SuggestFromRepository({ onApply }: SuggestFromRepositoryProps) {
  const [open, setOpen] = useState(false);
  const size = useIsDesktop() ? 'sm' : 'lg';
  return (
    <Stack direction="horizontal">
      <Button type="button" variant="outline" size={size} onClick={() => setOpen(true)}>
        <Icon name="search" size="xs" />
        Suggest from a repository
      </Button>
      {open && <SuggestDialog onClose={() => setOpen(false)} onApply={onApply} />}
    </Stack>
  );
}

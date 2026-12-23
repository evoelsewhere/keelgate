/**
 * @tier 3 — environments-scoped. The place of "Suggest from a repository" (US-007) in the Start
 * and Software steps of the wizard. It draws nothing until the suggestions are built.
 */

import type { SoftwareSelection } from '@keelgate/shared/api';

/** What a suggestion fills in. A part left out stays as it is. */
export interface RepositorySuggestion {
  sandboxImage?: string;
  software?: SoftwareSelection[];
  size?: 'small' | 'medium' | 'large' | 'x-large';
}

export interface SuggestFromRepositoryProps {
  onApply: (suggestion: RepositorySuggestion) => void;
}

export function SuggestFromRepository(_props: SuggestFromRepositoryProps): null {
  return null;
}

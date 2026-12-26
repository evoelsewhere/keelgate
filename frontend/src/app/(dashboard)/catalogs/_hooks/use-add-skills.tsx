'use client';

import { useState } from 'react';
import { useSearchParams } from 'next/navigation';
import { useHasScope, useTenantLocked } from '../../_components/permissions-provider';
import { AddSkillsDialog } from '../_components/add-skills-dialog';
import { SKILLS_WRITE_SCOPE } from '../_types';

/**
 * Adding skills and plugins, from the library and from the sources. `?add=owner/repo` opens the
 * dialog on that repository, for a person who may add.
 */
export function useAddSkills(): { allowed: boolean; open: () => void; dialog: React.ReactNode } {
  const [adding, setAdding] = useState(false);
  const address = useSearchParams()?.get('add');
  const mayAdd = useHasScope(SKILLS_WRITE_SCOPE);
  const locked = useTenantLocked();
  const allowed = mayAdd && !locked;

  const close = () => {
    setAdding(false);
    if (!address) return;
    // Without `add`, so that a reload does not open the dialog again.
    const query = new URLSearchParams(window.location.search);
    query.delete('add');
    const { pathname } = window.location;
    window.history.replaceState(null, '', query.size ? `${pathname}?${query}` : pathname);
  };

  return {
    allowed,
    open: () => setAdding(true),
    dialog: (adding || (!!address && allowed)) && (
      <AddSkillsDialog {...(address && { initialAddress: address })} onClose={close} />
    ),
  };
}

/** The sections of the Configure dialog of an agent, in the order of the builder's steps. */

import type { SectionNavSection } from '@keelgate/hades';

export const CONFIG_SECTIONS: SectionNavSection[] = [
  { id: 'identity', title: 'Identity', icon: 'user' },
  { id: 'behaviour', title: 'Behaviour', icon: 'bot' },
  { id: 'skills', title: 'Skills and plugins', icon: 'library' },
  { id: 'tools', title: 'Tools & access', icon: 'wrench' },
  { id: 'network', title: 'Network access', icon: 'network' },
  { id: 'guardrails', title: 'Guardrails', icon: 'shield' },
  { id: 'danger', title: 'Delete agent', icon: 'trash', tone: 'danger' },
];

/** What an accept made, carried to the source's page. It lasts until that page has shown it. */

import type { AcceptSkillDraftResponse } from '@keelgate/shared/api';

export type AcceptNotice = Pick<AcceptSkillDraftResponse, 'bundles' | 'warnings'> & {
  update: boolean;
};

let pending: { slug: string; notice: AcceptNotice } | null = null;

export function keepNotice(slug: string, notice: AcceptNotice) {
  pending = { slug, notice };
}

export const noticeFor = (slug: string) => (pending?.slug === slug ? pending.notice : null);

export function dropNotice() {
  pending = null;
}

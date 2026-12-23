// RSC: loads one skill source.

import { loadErrorMessage } from '@keelgate/lib/load-error';
import { getSession, isSessionValid } from '@keelgate/server/session';
import { loadSource } from '../../_services/skills-server';
import { decodeParam } from '../../_types';
import { SourcePage } from './_components/source-page';

interface Props {
  params: Promise<{ slug: string }>;
}

export default async function SkillSourcePage({ params }: Props) {
  const slug = decodeParam((await params).slug);
  const session = await getSession();
  const result = isSessionValid(session)
    ? await loadSource(session.accessToken, slug)
    : { ok: false as const, status: 401, message: loadErrorMessage(401, 'this source') };
  return (
    <SourcePage
      key={slug}
      initialSource={result.ok ? result.data : null}
      initialError={result.ok ? null : { status: result.status, message: result.message }}
    />
  );
}

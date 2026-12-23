// The preview of an import, an upload or an update, before anything is saved.

import { decodeParam } from '../../_types';
import { DraftPage } from './_components/draft-page';

interface Props {
  params: Promise<{ id: string }>;
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}

const one = (value: string | string[] | undefined) =>
  typeof value === 'string' ? value : undefined;

export default async function SkillDraftPage({ params, searchParams }: Props) {
  const [route, query] = await Promise.all([params, searchParams]);
  const id = decodeParam(route.id);
  return (
    <DraftPage
      // Another preview starts with nothing chosen.
      key={id}
      id={id}
      origin={{
        address: one(query.address),
        catalog: one(query.catalog),
        integration: one(query.integration),
        source: one(query.source),
        upload: !!query.upload,
      }}
    />
  );
}

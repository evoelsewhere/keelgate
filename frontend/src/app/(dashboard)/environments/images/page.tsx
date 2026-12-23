// RSC: fetches the tenant's sandbox images server-side.

import { getSession, isSessionValid } from '@keelgate/server/session';
import { listImages } from '@keelgate/server/sandbox-images-client';
import { ImagesPage } from '../_components/images-page';

export default async function SandboxImagesRoute() {
  const session = await getSession();
  const list = isSessionValid(session)
    ? await listImages(session.accessToken).catch(() => null)
    : null;

  return (
    <ImagesPage
      images={list?.sandbox_images ?? []}
      apiAuthoring={list?.api_authoring ?? true}
      error={list ? null : 'The sandbox images could not be read.'}
    />
  );
}

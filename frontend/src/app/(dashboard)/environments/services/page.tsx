// RSC: fetches the tenant's own services server-side.

import { getSession, isSessionValid } from '@keelgate/server/session';
import { listServices } from '@keelgate/server/sandbox-services-client';
import { ServicesPage } from '../_components/services-page';

export default async function TeamServicesRoute() {
  const session = await getSession();
  const list = isSessionValid(session)
    ? await listServices(session.accessToken).catch(() => null)
    : null;

  return (
    <ServicesPage
      services={list?.services ?? []}
      apiAuthoring={list?.api_authoring ?? true}
      error={list ? null : 'Your services could not be read.'}
    />
  );
}

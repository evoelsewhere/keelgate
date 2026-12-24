'use client';

import { useEffect } from 'react';
import { useRouter } from 'next/navigation';

import { APP_ROUTES } from '@keelgate/lib/routing';
import { usePermissions } from '../_components/permissions-provider';
import { isEntryVisible, MODEL_GATEWAY_PAGES } from '../_utils';

// Sends the caller to the first Model Gateway page they can open. My Usage needs no scope.
export default function ModelGatewayIndex() {
  const router = useRouter();
  const { scopes, loaded } = usePermissions();

  useEffect(() => {
    if (!loaded) return;
    const first = MODEL_GATEWAY_PAGES.find((page) => isEntryVisible(page, scopes));
    router.replace(first?.href ?? APP_ROUTES.modelGateway.myUsage);
  }, [loaded, scopes, router]);

  return null;
}

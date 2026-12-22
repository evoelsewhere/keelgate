import { redirect } from 'next/navigation';

import { APP_ROUTES } from '@keelgate/lib/routing';

/** The old usage address. Analytics took its place (the inference analytics ADR of 2026-04-27). */
export default function UsagePage() {
  redirect(APP_ROUTES.modelGateway.analytics);
}

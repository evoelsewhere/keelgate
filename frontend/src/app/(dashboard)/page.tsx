// The console opens on the Dashboard.

import { redirect } from 'next/navigation';
import { APP_ROUTES } from '@keelgate/lib/routing';

export default function HomeRoute() {
  redirect(APP_ROUTES.dashboard);
}

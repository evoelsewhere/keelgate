/**
 * /api/platform-settings: BFF proxy for the settings of the install.
 *
 * GET 200 { data: PlatformSettingsView }
 *     401 { code: 'unauthorized', message }
 *     403 { code: 'not_platform_tenant' | ..., message }
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { loadPlatformSettings } from '../../(dashboard)/settings/platform/_services/settings-server';

export const GET = withAuth(async (_req, session) =>
  NextResponse.json({ data: await loadPlatformSettings(session.accessToken) }),
);

'use client';

/**
 * @tier 3 — dashboard-scoped. Keeps the browser's time zone in a cookie, for the pages and routes
 * that count calendar days on the server.
 */
import { useLayoutEffect } from 'react';
import { useRouter } from 'next/navigation';
import { TIME_ZONE_COOKIE } from '@keelgate/lib/time-zone';
import { localTimeZone } from '@keelgate/utils';

const YEAR_SECONDS = 31_536_000;

export function TimeZoneCookie() {
  const router = useRouter();
  // A layout effect runs before the effects in which the page reads its figures.
  useLayoutEffect(() => {
    const cookie = `${TIME_ZONE_COOKIE}=${encodeURIComponent(localTimeZone())}`;
    if (document.cookie.split('; ').includes(cookie)) return;
    const secure = window.location.protocol === 'https:' ? '; Secure' : '';
    document.cookie = `${cookie}; Path=/; Max-Age=${YEAR_SECONDS}; SameSite=Lax${secure}`;
    // The page was rendered for another zone, or for none.
    router.refresh();
  }, [router]);
  return null;
}

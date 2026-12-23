import { PlatformSettingsPage } from './_components/platform-settings-page';
import { themeInUse } from './_services/settings-server';

export default async function PlatformSettingsRoute({
  searchParams,
}: {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}) {
  const { theme } = await searchParams;
  return (
    <PlatformSettingsPage defaultThemeShown={theme === 'default'} themeInUse={await themeInUse()} />
  );
}

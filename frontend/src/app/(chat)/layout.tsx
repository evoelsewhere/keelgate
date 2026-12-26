import { PreferencesProvider } from '@keelgate/app/(dashboard)/_preferences/preferences-context';
import { getPreferences } from '@keelgate/app/(dashboard)/_preferences/preferences-server';
import { mergeWithDefaults } from '@keelgate/app/(dashboard)/_preferences/preferences.schema';
import { getSession, isSessionValid } from '@keelgate/server/session';
import { ChatFrame } from './_components/chat-frame';

/**
 * The chat page and the run page fill the viewport. The viewer's saved preferences are read on the
 * server, as in the dashboard's layout, so the panes have the widths they were left at in the first
 * HTML.
 */
export default async function ChatLayout({ children }: { children: React.ReactNode }) {
  const session = await getSession();
  const initialPreferences = isSessionValid(session)
    ? await getPreferences(session.accessToken)
    : mergeWithDefaults({});
  return (
    <PreferencesProvider initialPreferences={initialPreferences}>
      <ChatFrame>{children}</ChatFrame>
    </PreferencesProvider>
  );
}

import { ScopeGuard } from '../../_components';

export default function PlatformSettingsLayout({ children }: { children: React.ReactNode }) {
  return <ScopeGuard scope="platform:settings:read">{children}</ScopeGuard>;
}

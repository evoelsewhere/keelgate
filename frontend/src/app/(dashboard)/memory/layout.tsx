import { ScopeGuard } from '../_components';

export default function MemoryLayout({ children }: { children: React.ReactNode }) {
  return <ScopeGuard scope="agents:memories:read">{children}</ScopeGuard>;
}

import { ScopeGuard } from '../_components';

export default function FactoriesLayout({ children }: { children: React.ReactNode }) {
  return (
    <ScopeGuard scope="agents:types:read" within={['factories:read', 'factories:create']}>
      {children}
    </ScopeGuard>
  );
}

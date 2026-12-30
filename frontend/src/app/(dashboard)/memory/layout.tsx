import { MemoryGuard } from './_components/memory-guard';

export default function MemoryLayout({ children }: { children: React.ReactNode }) {
  return <MemoryGuard>{children}</MemoryGuard>;
}

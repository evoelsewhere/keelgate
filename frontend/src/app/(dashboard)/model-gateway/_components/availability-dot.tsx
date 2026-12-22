import { StatusDot } from '@keelgate/hades';
import type { ModelStatus } from '../_types';

interface AvailabilityDotProps {
  status: ModelStatus;
}

export function AvailabilityDot({ status }: AvailabilityDotProps) {
  return (
    <StatusDot
      status={status === 'available' ? 'healthy' : 'error'}
      size="sm"
      role="img"
      aria-label={status === 'available' ? 'Available' : 'Unavailable'}
    />
  );
}

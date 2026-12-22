import type { HealthResponse } from '@keelgate/shared/api';

/**
 * Creates a `HealthResponse` with sensible defaults.
 * Pass partial overrides to customise specific fields.
 */
export function createHealthResponse(overrides: Partial<HealthResponse> = {}): HealthResponse {
  return {
    status: 'healthy',
    service: 'keelgate-identity',
    timestamp: new Date().toISOString(),
    ...overrides,
  };
}

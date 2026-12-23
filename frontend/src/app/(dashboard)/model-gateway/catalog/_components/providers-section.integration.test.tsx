import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import { ProvidersSection } from './providers-section';
import type { ProviderStatusWire } from '../../_services/catalog-server';
import { stubViewport } from '../../_components/set-viewport';

// The tables are the wide layout; a narrow viewport swaps them for cards (see the narrow suites).
beforeEach(() => stubViewport(true));
afterEach(() => vi.restoreAllMocks());

function provider(overrides: Partial<ProviderStatusWire> = {}): ProviderStatusWire {
  return {
    name: 'compatible:openrouter',
    type: 'compatible',
    resource: 'openrouter',
    location: 'https://openrouter.ai/api/v1',
    credential_mode: 'secret',
    status: 'ready',
    model_count: 2,
    ...overrides,
  };
}

describe('ProvidersSection', () => {
  it('shows the resource to apply when no provider is registered', () => {
    renderWithProviders(<ProvidersSection providers={[]} />);
    expect(screen.getByText(/No providers yet/)).toBeInTheDocument();
    expect(screen.getByText(/kind: InferenceProvider/)).toBeInTheDocument();
  });

  it('lists each provider with its resource, credentials and status', () => {
    renderWithProviders(
      <ProvidersSection
        providers={[
          provider(),
          provider({
            name: 'bedrock:us',
            type: 'bedrock',
            resource: 'us',
            location: 'us-west-2',
            credential_mode: 'workload identity',
            status: 'error',
            error: 'list models: AccessDenied',
            model_count: 0,
          }),
        ]}
      />,
    );
    expect(screen.getByTitle('Compatible endpoint: openrouter')).toHaveTextContent('openrouter');
    expect(screen.getByText('InferenceProvider/openrouter')).toBeInTheDocument();
    expect(screen.getByTitle('AWS Bedrock: us')).toHaveTextContent('us');
    expect(screen.getByText('InferenceProvider/us')).toBeInTheDocument();
    expect(screen.getByText('Workload identity')).toBeInTheDocument();
    expect(screen.getByText('list models: AccessDenied')).toBeInTheDocument();
    expect(screen.getByText('Ready')).toBeInTheDocument();
    expect(screen.getByText('Error')).toBeInTheDocument();
  });

  it('reports a failed request instead of an empty registry', () => {
    renderWithProviders(<ProvidersSection providers={[]} error="gateway unavailable" />);
    expect(screen.getByText(/Failed to load providers: gateway unavailable/)).toBeInTheDocument();
    expect(screen.queryByText(/No providers yet/)).not.toBeInTheDocument();
  });
});

describe('on a phone', () => {
  beforeEach(() => stubViewport(false));

  it('lists providers as cards with their status, models and endpoint', () => {
    renderWithProviders(
      <ProvidersSection
        providers={[
          {
            name: 'bedrock:prod',
            type: 'bedrock',
            display_name: 'AWS Bedrock (prod)',
            resource: 'prod',
            location: 'us-east-1',
            credential_mode: 'workload identity',
            status: 'error',
            error: 'discovery failed: upstream returned 401',
            model_count: 12,
          },
        ]}
      />,
    );
    expect(screen.queryByRole('table')).not.toBeInTheDocument();
    expect(screen.getByText('AWS Bedrock (prod)')).toBeInTheDocument();
    expect(screen.getByText('AWS Bedrock: prod')).toBeInTheDocument();
    expect(screen.getByText('Error')).toBeInTheDocument();
    expect(screen.getByText('us-east-1')).toBeInTheDocument();
    expect(screen.getByText('discovery failed: upstream returned 401')).toBeInTheDocument();
  });
});

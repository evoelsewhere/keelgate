import { render, screen } from '@testing-library/react';
import { renderToString } from 'react-dom/server';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Text } from '@keelgate/hades';
import { getApiHost } from '@keelgate/server/api-host';
import { ApiHostProvider, useApiHost } from './api-host';
import { buildMcpConfig, mcpServerUrl } from './mcp';

function Host() {
  return <Text data-testid="host">{useApiHost() ?? 'unknown'}</Text>;
}

const CUSTOM = 'gateway.example.com:8443';

function withHost(apiHost: string | null) {
  return (
    <ApiHostProvider apiHost={apiHost}>
      <Host />
    </ApiHostProvider>
  );
}

afterEach(() => vi.unstubAllEnvs());

describe('useApiHost', () => {
  it('is api.<console host> in the browser when the install names none', () => {
    render(withHost(null));
    expect(screen.getByTestId('host')).toHaveTextContent(`api.${window.location.host}`);
  });

  it('is the configured host, with its port', () => {
    render(withHost(CUSTOM));
    expect(screen.getByTestId('host')).toHaveTextContent(CUSTOM);
  });

  it('has the configured host in the server markup, and no guess without one', () => {
    expect(renderToString(withHost(CUSTOM))).toContain(CUSTOM);
    expect(renderToString(withHost(null))).toContain('unknown');
  });
});

describe('getApiHost', () => {
  it('reads the setting when asked', () => {
    vi.stubEnv('KEELGATE_API_HOST', CUSTOM);
    expect(getApiHost()).toBe(CUSTOM);
  });

  it('is null when the setting is empty, as compose passes an unset one', () => {
    vi.stubEnv('KEELGATE_API_HOST', '');
    expect(getApiHost()).toBeNull();
  });
});

describe('MCP addresses', () => {
  it('are on the API host', () => {
    expect(mcpServerUrl(CUSTOM, 'github')).toBe(`https://${CUSTOM}/v1/mcp/github`);
    expect(buildMcpConfig(CUSTOM, 'code', ['github'])).toContain(`https://${CUSTOM}/v1/mcp/github`);
  });

  it('are empty until the host is known', () => {
    expect(mcpServerUrl(null, 'github')).toBe('');
  });
});

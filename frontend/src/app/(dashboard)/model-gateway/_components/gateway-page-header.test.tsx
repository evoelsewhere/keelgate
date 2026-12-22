import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { Button, Text } from '@keelgate/hades';
import { GatewayPageHeader } from './gateway-page-header';

describe('GatewayPageHeader', () => {
  it('renders the title as the page heading with its description, badge and actions', () => {
    render(
      <GatewayPageHeader
        title="Models"
        description="Every model."
        badge={<Text>Operational</Text>}
        actions={<Button>Refresh</Button>}
      />,
    );
    expect(screen.getByRole('heading', { level: 1, name: 'Models' })).toBeInTheDocument();
    expect(screen.getByText('Every model.')).toBeInTheDocument();
    expect(screen.getByText('Operational')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Refresh' })).toBeInTheDocument();
  });

  it('leaves out the description and actions when there are none', () => {
    render(<GatewayPageHeader title="Setup" />);
    expect(screen.getByRole('heading', { name: 'Setup' })).toBeInTheDocument();
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });
});

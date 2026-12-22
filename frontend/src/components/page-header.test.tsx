import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { Button } from '@keelgate/hades';
import { PageHeader } from './page-header';

describe('PageHeader', () => {
  it('names the page with the one level-one heading and describes it', () => {
    render(<PageHeader title="Runs" description="Every run you can see." />);
    expect(screen.getByRole('heading', { level: 1, name: 'Runs' })).toBeInTheDocument();
    expect(screen.getByText('Every run you can see.')).toBeInTheDocument();
  });

  it('wraps its actions in a row of their own that stacks under the title on narrow screens', () => {
    const { container } = render(
      <PageHeader
        title="Agents"
        actions={
          <>
            <Button>New run</Button>
            <Button>New agent</Button>
          </>
        }
      />,
    );
    const header = container.querySelector('[data-slot="page-header"]');
    const actions = container.querySelector('[data-slot="page-header-actions"]');
    expect(header?.className).toMatch(/\bflex-col\b/);
    expect(header?.className).toMatch(/\blg:flex-row\b/);
    expect(actions?.className).toMatch(/\bflex-wrap\b/);
    expect(screen.getByRole('button', { name: 'New agent' })).toBeInTheDocument();
  });

  it('leaves out the actions row when there are none', () => {
    const { container } = render(<PageHeader title="Events" />);
    expect(container.querySelector('[data-slot="page-header-actions"]')).toBeNull();
  });
});

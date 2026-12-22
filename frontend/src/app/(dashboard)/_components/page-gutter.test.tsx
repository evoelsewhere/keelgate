import { describe, it, expect } from 'vitest';
import { render, screen } from '@testing-library/react';
import { Text } from '@keelgate/hades';
import { PageGutter } from './page-gutter';

describe('PageGutter', () => {
  it('pads page content once with the standard gutter', () => {
    const { container } = render(
      <PageGutter>
        <Text>Page</Text>
      </PageGutter>,
    );
    expect(container.querySelectorAll('.p-4')).toHaveLength(1);
  });

  it('caps the page at the page width and centres it', () => {
    render(
      <PageGutter>
        <Text>Page</Text>
      </PageGutter>,
    );
    const column = screen.getByText('Page').parentElement;
    expect(column).toHaveStyle({ maxWidth: '1400px' });
    expect(column).toHaveStyle({ marginInline: 'auto' });
  });
});

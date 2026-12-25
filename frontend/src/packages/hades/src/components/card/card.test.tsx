import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { Card, CardContent, CardHeader } from './card';

describe('Card plain', () => {
  it('draws no box, and its parts lose their inline padding and rule', () => {
    render(
      <Card plain data-testid="card">
        <CardHeader title="Access" divider data-testid="header" />
        <CardContent padded data-testid="content">
          Body
        </CardContent>
      </Card>,
    );
    expect(screen.getByTestId('card')).toHaveClass('border-0', 'bg-transparent', 'rounded-none');
    expect(screen.getByTestId('header')).not.toHaveClass('px-6');
    expect(screen.getByTestId('header')).not.toHaveClass('border-b');
    expect(screen.getByTestId('content')).toHaveClass('p-0');
  });

  it('leaves a boxed card inside it as it is', () => {
    render(
      <Card plain>
        <Card data-testid="inner">
          <CardContent data-testid="content">Body</CardContent>
        </Card>
      </Card>,
    );
    expect(screen.getByTestId('inner')).toHaveClass('border-border-subtle', 'rounded-lg');
    expect(screen.getByTestId('content')).toHaveClass('px-6');
  });
});

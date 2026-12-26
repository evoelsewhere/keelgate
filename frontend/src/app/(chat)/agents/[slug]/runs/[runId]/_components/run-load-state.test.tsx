import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import { RunLoadFailure, RunLoading } from './run-load-state';

const failure = (status: number | null, onRetry = vi.fn()) =>
  render(
    <RunLoadFailure status={status} message="The service did not answer." onRetry={onRetry} />,
  );

describe('RunLoadFailure', () => {
  it('says that a run was not found, without saying whether it exists', () => {
    failure(404);
    expect(screen.getByText('Run not found')).toBeInTheDocument();
    expect(
      screen.getByText('It may have been deleted, or you may not have access.'),
    ).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'All runs' })).toHaveAttribute('href', '/runs');
    expect(screen.queryByRole('button', { name: 'Try again' })).toBeNull();
  });

  it('offers another try when the read failed', () => {
    const onRetry = vi.fn();
    failure(502, onRetry);
    expect(screen.getByText('Run did not load')).toBeInTheDocument();
    expect(screen.getByText('The service did not answer.')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(onRetry).toHaveBeenCalled();
  });

  it('says that access is denied, with nothing to retry', () => {
    failure(403);
    expect(screen.getByText('Run unavailable')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Try again' })).toBeNull();
  });
});

describe('RunLoading', () => {
  it('says that the run is loading and draws nothing that reads as data', () => {
    const { container } = renderWithProviders(<RunLoading layout="wide" />);
    expect(screen.getByRole('status', { name: 'Loading run' })).toBeInTheDocument();
    expect(container.textContent).toBe('');
  });
});

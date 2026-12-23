import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';

import { TryRouter } from './try-router';
import * as api from '../_services/triggers-api';

vi.mock('../_services/triggers-api', () => ({
  listDeliveryPage: vi.fn(),
  previewRouting: vi.fn(),
}));

const AGENTS = [{ id: 'at_rev', slug: 'code-reviewer', name: 'Code Reviewer' }];
const ROUTING = {
  candidates: ['at_rev'],
  model: 'openai/mini',
  confidence: 'balanced' as const,
  fallback_agent_type_id: null,
};

describe('TryRouter', () => {
  beforeEach(() => {
    vi.mocked(api.listDeliveryPage).mockResolvedValue({
      deliveries: [],
      nextCursor: null,
      error: null,
    });
    vi.mocked(api.previewRouting).mockReset();
  });

  it('says it costs a model call and asks about the typed text only when asked', async () => {
    vi.mocked(api.previewRouting).mockResolvedValue({
      decision: null,
      error: 'You may not use this model.',
    });
    render(
      <TryRouter kind="manual" promptTemplate="Handle it" routing={ROUTING} agents={AGENTS} />,
    );
    expect(screen.getByText(/Nothing starts. It costs one model call./)).toBeTruthy();
    const button = screen.getByRole('button', { name: 'Try it' });
    expect(button).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Message'), { target: { value: 'review this' } });
    expect(api.previewRouting).not.toHaveBeenCalled();
    fireEvent.click(button);
    expect(await screen.findByText('You may not use this model.')).toBeTruthy();
    expect(api.previewRouting).toHaveBeenCalledWith({
      kind: 'manual',
      prompt_template: 'Handle it',
      routing: ROUTING,
      text: 'review this',
    });
  });
});

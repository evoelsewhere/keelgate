import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { VIEWPORT, setViewportWidth } from '@keelgate/test-utils/viewport';
import { ClampedMarkdownCard } from './clamped-markdown-card';

const card = () => (
  <ClampedMarkdownCard
    title="Instructions"
    content={'First line.\n\nThird line.\n'}
    label="instructions"
  />
);

const ownRow = () => document.querySelector('[data-slot="markdown-controls"]');

describe('ClampedMarkdownCard', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    setViewportWidth(VIEWPORT.desktop);
  });

  it('keeps its controls in the header where there is room', () => {
    setViewportWidth(VIEWPORT.desktop);
    render(card());
    expect(screen.getByRole('button', { name: 'Copy instructions' })).toBeInTheDocument();
    expect(ownRow()).toBeNull();
  });

  it('puts the controls on a line of their own on a phone, so the title is not covered', () => {
    setViewportWidth(VIEWPORT.phone);
    render(card());
    const copy = screen.getByRole('button', { name: 'Copy instructions' });
    expect(copy).toBeInTheDocument();
    expect(ownRow()).toContainElement(copy);
  });

  it('holds prose to 72 characters, and not the raw text', async () => {
    render(card());
    const prose = () => document.querySelector('[style*="72ch"]');
    expect(prose()).toHaveTextContent('First line.');
    await userEvent.click(screen.getByRole('button', { name: 'Raw' }));
    expect(prose()).toBeNull();
  });

  it('says how many lines a clamped text has', async () => {
    vi.spyOn(HTMLElement.prototype, 'scrollHeight', 'get').mockReturnValue(900);
    vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(300);
    render(card());
    const all = screen.getByRole('button', { name: 'Show all 3 lines' });
    expect(all).toHaveAttribute('aria-expanded', 'false');
    await userEvent.click(all);
    expect(screen.getByRole('button', { name: 'Show less' })).toHaveAttribute(
      'aria-expanded',
      'true',
    );
  });
});

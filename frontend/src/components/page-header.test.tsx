import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Button, Text } from '@keelgate/hades';
import { setViewportWidth } from '../test-utils/viewport';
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

  it('keeps one level-one heading with every part set', () => {
    render(
      <PageHeader
        title="code-reviewer"
        leading={<Text as="span">mark</Text>}
        status={<Text as="span">Active</Text>}
        about="Reviews pull requests."
        facts={[{ label: 'Agent ID', value: 'agt_1' }]}
        primaryAction={<Button>New run</Button>}
      />,
    );
    expect(screen.getAllByRole('heading', { level: 1 })).toHaveLength(1);
    expect(screen.getByRole('heading', { level: 1, name: 'code-reviewer' })).toBeInTheDocument();
    expect(screen.getByText('Active')).toBeInTheDocument();
  });

  it('names each fact and copies the ones that can be copied', () => {
    render(
      <PageHeader
        title="code-reviewer"
        facts={[
          { label: 'Agent ID', value: 'agt_1', mono: true, copy: 'agt_1' },
          { label: 'Owner', value: 'Maya Chen' },
        ]}
      />,
    );
    expect(screen.getByRole('group', { name: 'Agent ID' })).toHaveTextContent('agt_1');
    expect(screen.getByRole('group', { name: 'Owner' })).toHaveAttribute('title', 'Owner');
    expect(screen.getByRole('button', { name: 'Copy Agent ID' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Copy Owner' })).toBeNull();
  });

  it('opens the longer explanation from the keyboard and returns focus on Escape', async () => {
    render(<PageHeader title="Grants" about="A grant gives a principal scopes." />);
    const about = screen.getByRole('button', { name: 'About Grants' });
    expect(screen.queryByText('A grant gives a principal scopes.')).toBeNull();

    about.focus();
    await userEvent.keyboard('{Enter}');
    expect(screen.getByRole('dialog', { name: 'About Grants' })).toHaveTextContent(
      'A grant gives a principal scopes.',
    );

    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(about).toHaveFocus();
  });

  describe('action order', () => {
    afterEach(() => vi.restoreAllMocks());
    const header = (
      <PageHeader
        title="Agents"
        actions={<Button>New run</Button>}
        primaryAction={<Button>New agent</Button>}
      />
    );
    const names = () => screen.getAllByRole('button').map((b) => b.textContent);

    it('puts the primary action last on a wide screen', () => {
      setViewportWidth(1280);
      render(header);
      expect(names()).toEqual(['New run', 'New agent']);
    });

    it('puts it first on a phone and lets it grow', () => {
      setViewportWidth(375);
      const { container } = render(header);
      expect(names()).toEqual(['New agent', 'New run']);
      expect(container.querySelector('[data-slot="page-header-primary"]')?.className).toMatch(
        /\bflex-1\b/,
      );
    });
  });

  it('leaves out the actions row when there are none', () => {
    const { container } = render(<PageHeader title="Events" />);
    expect(container.querySelector('[data-slot="page-header-actions"]')).toBeNull();
  });
});

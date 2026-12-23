import { describe, it, expect, vi } from 'vitest';
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { Wizard } from './wizard';

type HintProps = { hint?: string; hintVariant?: 'error' | 'warning' };

function renderWizard(props: HintProps) {
  const ui = (p: HintProps) => (
    <Wizard open onClose={() => {}} icon="rocket" title="Demo" {...p}>
      <Wizard.Step>
        <button type="button">Content</button>
      </Wizard.Step>
    </Wizard>
  );
  const view = render(ui(props));
  return { rerender: (p: HintProps) => view.rerender(ui(p)) };
}

const slot = () => document.querySelector('[data-slot="wizard-hint"]');

describe('Wizard hint banner', () => {
  it('is closed with no alert when there is no hint', () => {
    renderWizard({});
    expect(slot()).toHaveAttribute('data-state', 'closed');
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('shows the hint as an alert and opens', () => {
    renderWizard({ hint: 'Choose a user.' });
    expect(slot()).toHaveAttribute('data-state', 'open');
    expect(screen.getByRole('alert')).toHaveTextContent('Choose a user.');
  });

  it('opens when a hint appears and closes when it clears', () => {
    const { rerender } = renderWizard({});
    rerender({ hint: 'Add a name to continue.' });
    expect(slot()).toHaveAttribute('data-state', 'open');
    expect(screen.getByRole('alert')).toHaveTextContent('Add a name to continue.');
    rerender({});
    expect(slot()).toHaveAttribute('data-state', 'closed');
  });

  it('follows a hint change without closing', () => {
    const { rerender } = renderWizard({ hint: 'First.' });
    rerender({ hint: 'Second.', hintVariant: 'warning' });
    expect(slot()).toHaveAttribute('data-state', 'open');
    expect(screen.getByRole('alert')).toHaveTextContent('Second.');
  });
});

describe('Wizard.Success', () => {
  const steps = (
    <Wizard.Steps
      label="Create"
      steps={[{ id: 'a', title: 'A' }]}
      current={0}
      maxVisited={0}
      onGoTo={() => {}}
    />
  );
  const footer = <Wizard.Footer onNext={() => {}} />;

  it('renders the title, description, children and actions', () => {
    render(
      <Wizard open onClose={() => {}} icon="rocket" title="Demo">
        <Wizard.Success
          title="Thing created"
          description="It is ready."
          actions={<button type="button">Done</button>}
        >
          <p>Extra body</p>
        </Wizard.Success>
      </Wizard>,
    );
    expect(screen.getByRole('heading', { name: 'Thing created' })).toBeInTheDocument();
    expect(screen.getByText('It is ready.')).toBeInTheDocument();
    expect(screen.getByText('Extra body')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Done' })).toBeInTheDocument();
    expect(document.querySelector('[data-slot="wizard-success"]')).not.toBeNull();
  });

  it('focuses the title on mount without adding it to the tab order', () => {
    render(
      <Wizard open onClose={() => {}} icon="rocket" title="Demo">
        <Wizard.Success
          title="Thing created"
          description="It is ready."
          actions={<button type="button">Done</button>}
        >
          <p>Secret body</p>
        </Wizard.Success>
      </Wizard>,
    );
    const heading = screen.getByRole('heading', { name: 'Thing created' });
    expect(document.activeElement).toBe(heading);
    expect(heading).toHaveAttribute('tabindex', '-1');
  });

  it('focuses the title again each time it mounts, not on re-render', () => {
    const ui = (mode: 'step' | 'a' | 'a2') =>
      mode === 'step' ? (
        <Wizard open onClose={() => {}} icon="rocket" title="Demo">
          <Wizard.Step>
            <button type="button">Content</button>
          </Wizard.Step>
        </Wizard>
      ) : (
        <Wizard open onClose={() => {}} icon="rocket" title="Demo">
          <Wizard.Success
            title="Done"
            actions={<button type="button">Again</button>}
            description={mode === 'a2' ? 'changed' : undefined}
          />
        </Wizard>
      );
    const view = render(ui('step'));
    view.rerender(ui('a'));
    expect(document.activeElement).toBe(screen.getByRole('heading', { name: 'Done' }));
    screen.getByRole('button', { name: 'Again' }).focus();
    view.rerender(ui('a2'));
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Again' }));
    view.rerender(ui('step'));
    view.rerender(ui('a'));
    expect(document.activeElement).toBe(screen.getByRole('heading', { name: 'Done' }));
  });

  it('hides the steps and footer as a direct child', () => {
    render(
      <Wizard open onClose={() => {}} icon="rocket" title="Demo" steps={steps} footer={footer}>
        <Wizard.Success title="Done" actions={<button type="button">Close</button>} />
      </Wizard>,
    );
    expect(screen.getByRole('heading', { name: 'Done' })).toBeInTheDocument();
    expect(document.querySelector('[data-slot="wizard-steps"]')).toBeNull();
    expect(document.querySelector('[data-slot="wizard-footer"]')).toBeNull();
  });

  it('renders the default icon when icon is omitted', () => {
    const iconHtml = (explicit: boolean) => {
      const { unmount } = render(
        <Wizard open onClose={() => {}} icon="rocket" title="Demo">
          {explicit ? (
            <Wizard.Success title="Done" icon="check-circle" actions={null} />
          ) : (
            <Wizard.Success title="Done" actions={null} />
          )}
        </Wizard>,
      );
      const html = document.querySelector(
        '[data-slot="wizard-success"] [data-slot="icon"]',
      )?.outerHTML;
      unmount();
      return html;
    };
    const defaulted = iconHtml(false);
    expect(defaulted).toBeDefined();
    expect(defaulted).toBe(iconHtml(true));
  });

  it('renders no description element when description is omitted', () => {
    render(
      <Wizard open onClose={() => {}} icon="rocket" title="Demo">
        <Wizard.Success title="Done" actions={null} />
      </Wizard>,
    );
    const success = document.querySelector('[data-slot="wizard-success"]');
    expect(screen.getByRole('heading', { name: 'Done' })).toBeInTheDocument();
    expect(success?.querySelectorAll('p')).toHaveLength(0);
  });

  it('keeps hiding the steps and footer for a plain fullPage Wizard.Step', () => {
    render(
      <Wizard open onClose={() => {}} icon="rocket" title="Demo" steps={steps} footer={footer}>
        <Wizard.Step fullPage>
          <p>Pick a kind</p>
        </Wizard.Step>
      </Wizard>,
    );
    expect(screen.getByText('Pick a kind')).toBeInTheDocument();
    expect(document.querySelector('[data-slot="wizard-steps"]')).toBeNull();
    expect(document.querySelector('[data-slot="wizard-footer"]')).toBeNull();
  });
});

describe('Wizard hint in the footer', () => {
  const ui = (props: HintProps) => (
    <Wizard
      open
      onClose={() => {}}
      icon="rocket"
      title="Demo"
      footer={<Wizard.Footer onNext={() => {}} nextDisabled />}
      {...props}
    >
      <Wizard.Step>
        <p>Form</p>
      </Wizard.Step>
    </Wizard>
  );
  const footerHint = () => document.querySelector('[data-slot="wizard-footer-hint"]');
  const next = () => screen.getByRole('button', { name: 'Continue' });

  it('puts an error beside Continue and describes the button with it', () => {
    render(ui({ hint: 'Give the trigger a name.' }));
    expect(footerHint()).toHaveTextContent('Give the trigger a name.');
    expect(footerHint()?.closest('[data-slot="wizard-footer"]')).not.toBeNull();
    expect(screen.getByRole('alert')).toBe(footerHint());
    expect(next()).toHaveAccessibleDescription('Give the trigger a name.');
    expect(slot()).toHaveAttribute('data-state', 'closed');
  });

  it('leaves a warning above the step, and does not describe the button with it', () => {
    render(ui({ hint: 'This image is large.', hintVariant: 'warning' }));
    expect(footerHint()).toBeNull();
    expect(slot()).toHaveAttribute('data-state', 'open');
    expect(next()).not.toHaveAttribute('aria-describedby');
  });

  it('draws nothing when there is no hint', () => {
    render(ui({}));
    expect(footerHint()).toBeNull();
    expect(screen.queryByRole('alert')).toBeNull();
  });
});

describe('Wizard.Steps', () => {
  const STEPS = [
    { id: 'a', title: 'Details' },
    { id: 'b', title: 'Sandbox' },
    { id: 'c', title: 'Access' },
    { id: 'd', title: 'Review' },
  ];
  const bar = (current: number, maxVisited: number, onGoTo = vi.fn()) => {
    render(
      <Wizard.Steps
        label="New thing"
        steps={STEPS}
        current={current}
        maxVisited={maxVisited}
        onGoTo={onGoTo}
      />,
    );
    return within(screen.getByRole('group', { name: 'New thing' }));
  };

  it('names every step and marks the current one', () => {
    const steps = bar(1, 2);
    expect(steps.getAllByRole('button').map((b) => b.getAttribute('aria-label'))).toEqual(
      STEPS.map((s) => s.title),
    );
    expect(steps.getByRole('button', { current: 'step' })).toHaveAccessibleName('Sandbox');
  });

  it('goes to a visited step, before or after the current one, and to no other', () => {
    const onGoTo = vi.fn();
    const steps = bar(1, 2, onGoTo);
    steps.getAllByRole('button').forEach((b) => fireEvent.click(b));
    expect(onGoTo.mock.calls).toEqual([[0], [1], [2]]);
    expect(steps.getByRole('button', { name: 'Review' })).toHaveAttribute('aria-disabled', 'true');
  });
});

describe('Wizard focus', () => {
  const open = (field: React.ReactNode) =>
    render(
      <Wizard
        open
        onClose={() => {}}
        icon="rocket"
        title="Demo"
        steps={
          <Wizard.Steps
            label="Demo"
            steps={[
              { id: 'a', title: 'A' },
              { id: 'b', title: 'B' },
            ]}
            current={0}
            maxVisited={0}
            onGoTo={() => {}}
          />
        }
      >
        <Wizard.Step>{field}</Wizard.Step>
      </Wizard>,
    );

  it('starts on the dialog, not on the first step', () => {
    open(<input aria-label="Name" />);
    expect(screen.getByRole('dialog')).toHaveFocus();
  });

  it('leaves the focus to a field that asks for it', () => {
    open(<input aria-label="Name" autoFocus />);
    expect(screen.getByRole('textbox', { name: 'Name' })).toHaveFocus();
  });
});

describe('Wizard step line on narrow screens', () => {
  const STEPS = [
    { id: 'a', title: 'Details' },
    { id: 'b', title: 'Sandbox' },
    { id: 'c', title: 'Access' },
  ];
  const line = () => document.querySelector('[data-slot="wizard-step-line"]');
  const open = (steps = STEPS, onGoTo = vi.fn(), onClose = vi.fn()) => {
    render(
      <Wizard
        open
        onClose={onClose}
        icon="rocket"
        title="Demo"
        steps={
          <Wizard.Steps
            label="New thing"
            steps={steps}
            current={1}
            maxVisited={1}
            onGoTo={onGoTo}
          />
        }
      >
        <Wizard.Step>
          <p>Form</p>
        </Wizard.Step>
      </Wizard>,
    );
    return onGoTo;
  };
  const openList = () => {
    fireEvent.click(screen.getByRole('button', { name: 'Steps' }));
    return screen.getByRole('dialog', { name: 'Visited steps' });
  };

  it('shows the step number, the number of steps and the name, below lg only', () => {
    open();
    expect(line()).toHaveTextContent('Step 2 of 3: Sandbox');
    expect(line()?.closest('.lg\\:hidden')).not.toBeNull();
  });

  it('opens a list of the visited steps and goes to the one picked', () => {
    const onGoTo = open();
    const items = within(openList()).getAllByRole('button');
    expect(items.map((i) => i.textContent)).toEqual(['1. Details', '2. Sandbox']);
    expect(items[1]).toHaveAttribute('aria-current', 'step');
    fireEvent.click(items[0]!);
    expect(onGoTo).toHaveBeenCalledWith(0);
    expect(screen.queryByRole('dialog', { name: 'Visited steps' })).toBeNull();
  });

  it('keeps a long step name inside the screen', () => {
    const long = 'Sandbox image, size and the network it may reach from a run';
    open([STEPS[0]!, { id: 'b', title: long }, STEPS[2]!]);
    const list = openList();
    expect(list.className).toContain('max-w-[calc(100vw-2rem)]');
    expect(within(list).getByText(`2. ${long}`).className).toContain('truncate');
  });

  it('closes only the list on Escape, not the wizard', () => {
    const onClose = vi.fn();
    open(STEPS, vi.fn(), onClose);
    const list = openList();
    fireEvent.keyDown(within(list).getAllByRole('button')[0]!, { key: 'Escape' });
    expect(screen.queryByRole('dialog', { name: 'Visited steps' })).toBeNull();
    expect(onClose).not.toHaveBeenCalled();
  });

  it('draws no line for a wizard of one step', () => {
    open([STEPS[0]!]);
    expect(line()).toBeNull();
  });

  it('names the steps without drawing a title in it', () => {
    open();
    expect(screen.getByRole('group', { name: 'New thing' })).not.toHaveTextContent('New thing');
  });
});

describe('Wizard closing', () => {
  const show = (dirty: boolean) => {
    const onClose = vi.fn();
    render(
      <Wizard open dirty={dirty} onClose={onClose} icon="rocket" title="Demo">
        <Wizard.Step>
          <button type="button">Content</button>
        </Wizard.Step>
      </Wizard>,
    );
    return onClose;
  };
  const close = () => fireEvent.click(screen.getByRole('button', { name: 'Close Demo' }));
  const escape = () =>
    fireEvent.keyDown(document.activeElement ?? document.body, { key: 'Escape' });

  it('closes at once when nothing was entered', () => {
    const onClose = show(false);
    close();
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it.each([
    ['the close button', close],
    ['Escape', escape],
  ])('asks before %s throws changes away', (_, leave) => {
    const onClose = show(true);
    leave();
    const question = screen.getByRole('dialog', { name: 'Discard your changes?' });
    expect(onClose).not.toHaveBeenCalled();
    fireEvent.click(within(question).getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByRole('dialog', { name: 'Discard your changes?' })).toBeNull();
    expect(onClose).not.toHaveBeenCalled();
    leave();
    fireEvent.click(screen.getByRole('button', { name: 'Discard' }));
    expect(onClose).toHaveBeenCalledTimes(1);
  });
});

describe('Wizard steps with the keyboard', () => {
  const items = ['One', 'Two', 'Three'].map((title) => ({ id: title, title }));
  const ui = (current: number) => (
    <Wizard
      open
      onClose={() => {}}
      icon="rocket"
      title="Demo"
      steps={
        <Wizard.Steps
          label="Demo"
          steps={items}
          current={current}
          maxVisited={1}
          onGoTo={() => {}}
        />
      }
    >
      <Wizard.Step>
        <h3>{items[current]!.title} heading</h3>
      </Wizard.Step>
    </Wizard>
  );
  const pip = (name: string) =>
    within(screen.getByRole('group', { name: 'Demo' })).getByRole('button', { name });
  const stops = () => items.map((s) => pip(s.title).tabIndex);

  it('moves the focus to the heading of the step after a change, and not on opening', () => {
    const { rerender } = render(ui(0));
    expect(screen.getByRole('heading', { name: 'One heading' })).not.toHaveFocus();
    rerender(ui(1));
    expect(screen.getByRole('heading', { name: 'Two heading' })).toHaveFocus();
  });

  it('has one tab stop among the pips, and moves between them with the arrows', () => {
    render(ui(1));
    expect(stops()).toEqual([-1, 0, -1]);
    act(() => pip('Two').focus());
    fireEvent.keyDown(pip('Two'), { key: 'ArrowRight' });
    expect(pip('Three')).toHaveFocus();
    expect(stops()).toEqual([-1, -1, 0]);
    fireEvent.keyDown(pip('Three'), { key: 'ArrowRight' });
    expect(pip('One')).toHaveFocus();
    fireEvent.keyDown(pip('One'), { key: 'End' });
    expect(pip('Three')).toHaveFocus();
    act(() => pip('Three').blur());
    expect(stops()).toEqual([-1, 0, -1]);
  });
});

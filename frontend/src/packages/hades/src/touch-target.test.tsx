import { describe, it, expect } from 'vitest';
import { render, screen } from '@testing-library/react';
import { Button } from './components/button';
import { Input } from './components/input';
import { NativeSelect } from './components/native-select';
import { NavItem } from './components/nav-item';
import { SegmentedControl } from './components/segmented-control';
import { Tabs, TabsList, TabsTrigger } from './components/tabs';
import { Toggle } from './components/toggle';

/**
 * Which rule each control takes. The heights themselves need a browser with a coarse pointer;
 * `touch-target.ts` holds the classes.
 */
describe('touch targets', () => {
  const GROWS = 'pointer-coarse:min-h-10';

  it.each(['xs', 'sm', 'md', 'icon', 'icon-sm'] as const)('grows a %s button', (size) => {
    render(<Button size={size}>Go</Button>);
    const button = screen.getByRole('button');
    expect(button).toHaveClass(GROWS);
    if (size.startsWith('icon')) expect(button).toHaveClass('pointer-coarse:min-w-10');
  });

  it('grows fields, tabs, segments and nav rows', () => {
    render(
      <>
        <Input aria-label="Name" />
        <NativeSelect aria-label="Kind" />
        <SegmentedControl options={[{ value: 'a', label: 'A' }]} value="a" onChange={() => {}} />
        <NavItem>Runs</NavItem>
        <Tabs defaultValue="t">
          <TabsList>
            <TabsTrigger value="t">Tab</TabsTrigger>
          </TabsList>
        </Tabs>
      </>,
    );
    expect(screen.getByLabelText('Name')).toHaveClass(GROWS);
    expect(screen.getByLabelText('Kind')).toHaveClass(GROWS);
    expect(screen.getByRole('button', { name: 'A' })).toHaveClass(GROWS);
    expect(screen.getByRole('button', { name: 'Runs' })).toHaveClass(GROWS);
    expect(screen.getByRole('tab')).toHaveClass(GROWS);
  });

  it('leaves an inline field the height of its sentence', () => {
    render(<Input variant="inline" aria-label="Every" />);
    expect(screen.getByLabelText('Every')).not.toHaveClass(GROWS);
  });

  it('keeps the drawn size of a switch and widens what takes the tap', () => {
    render(<Toggle checked onChange={() => {}} aria-label="On" />);
    const toggle = screen.getByRole('switch');
    expect(toggle.querySelector('[data-slot="toggle-track"]')).toHaveClass('h-5', 'w-9');
    // A mouse gets 24 px, and the margin gives back what that adds to the line.
    expect(toggle).toHaveClass('h-6', '-my-0.5', 'relative', 'pointer-coarse:before:-inset-3');
    expect(toggle).not.toHaveClass(GROWS);
  });
});

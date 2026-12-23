import { describe, it, expect, vi } from 'vitest';
import { render, screen, fireEvent, within } from '@testing-library/react';
import { SectionNav } from './section-nav';
import type { SectionNavSection } from './section-nav';

const SECTIONS: SectionNavSection[] = [
  { id: 'danger', title: 'Delete', icon: 'trash', tone: 'danger' },
  { id: 'identity', title: 'Identity', icon: 'user' },
  { id: 'behaviour', title: 'Behaviour', icon: 'bot', dirty: true },
  { id: 'tools', title: 'Tools', icon: 'wrench', dirty: true, invalid: true },
];

function open(onSelect = vi.fn()) {
  render(
    <SectionNav
      label="Configuration sections"
      sections={SECTIONS}
      current="behaviour"
      onSelect={onSelect}
    />,
  );
  return {
    onSelect,
    list: within(screen.getByRole('navigation', { name: 'Configuration sections' })),
    select: screen.getByRole('combobox', { name: 'Configuration sections' }),
  };
}

describe('SectionNav', () => {
  it('lists the sections in order with the danger ones last', () => {
    const titles = open()
      .list.getAllByRole('button')
      .map((b) => b.textContent);
    expect(titles).toEqual(['Identity', 'Behaviour', 'Tools', 'Delete']);
  });

  it('marks the section on screen', () => {
    expect(open().list.getByRole('button', { current: true })).toHaveTextContent('Behaviour');
  });

  it('says which section has unsaved changes and which was refused', () => {
    const { list, select } = open();
    expect(list.getAllByLabelText('Unsaved changes')).toHaveLength(1);
    expect(list.getAllByLabelText('Has an error')).toHaveLength(1);
    expect(within(select).getByRole('option', { name: 'Behaviour (unsaved)' })).toBeInTheDocument();
    expect(
      within(select).getByRole('option', { name: 'Tools (has an error)' }),
    ).toBeInTheDocument();
  });

  it('reports the section picked in the list and in the select', () => {
    const { list, select, onSelect } = open();
    fireEvent.click(list.getByRole('button', { name: 'Identity' }));
    fireEvent.change(select, { target: { value: 'danger' } });
    expect(onSelect.mock.calls).toEqual([['identity'], ['danger']]);
  });
});

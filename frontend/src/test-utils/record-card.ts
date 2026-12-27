import { screen } from '@testing-library/react';

/** The whole row that a button of this name opens: what a `RecordCard` says stands beside its button and not in it. */
export const recordCard = (name: string | RegExp): HTMLElement =>
  screen.getAllByRole('button', { name })[0]!.closest<HTMLElement>('[data-slot="record-card"]')!;

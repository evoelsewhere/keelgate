import { createEvent, fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { Form } from './form';

describe('Form', () => {
  it('never submits natively, which would load the page again', () => {
    const onSubmit = vi.fn();
    const { rerender } = render(
      <Form aria-label="New" onSubmit={onSubmit}>
        <input />
      </Form>,
    );
    const submit = () => {
      const form = screen.getByRole('form', { name: 'New' });
      const event = createEvent.submit(form);
      fireEvent(form, event);
      return event.defaultPrevented;
    };
    expect(submit()).toBe(true);
    expect(onSubmit).toHaveBeenCalledTimes(1);
    rerender(
      <Form aria-label="New">
        <input />
      </Form>,
    );
    expect(submit()).toBe(true);
  });
});

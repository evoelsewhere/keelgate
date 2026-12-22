import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { EmailSignInForm } from './email-sign-in-form';

function answer(status: number, body: object) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async () => new Response(JSON.stringify(body), { status })),
  );
}

async function submit(email: string) {
  const user = userEvent.setup();
  render(<EmailSignInForm />);
  await user.type(screen.getByLabelText('Email'), email);
  await user.click(screen.getByRole('button', { name: 'Continue' }));
}

describe('EmailSignInForm', () => {
  it('ties an unknown organisation to the field and keeps the email', async () => {
    answer(404, { error: 'not_found' });
    await submit('dev@unknown.example');
    const field = screen.getByLabelText('Email');
    const error = await screen.findByText(/No organisation found/);
    expect(field).toHaveAttribute('aria-invalid', 'true');
    expect(field.getAttribute('aria-describedby')).toBe(error.id);
    expect(field).toHaveValue('dev@unknown.example');
    vi.unstubAllGlobals();
  });

  it('says the sign-in service is not responding', async () => {
    answer(503, { error: 'oidc_provider_unavailable' });
    await submit('dev@acme.example');
    expect(await screen.findByRole('alert')).toHaveTextContent(
      "Your organisation's sign-in service is not responding. Try again in a few minutes.",
    );
    vi.unstubAllGlobals();
  });
});

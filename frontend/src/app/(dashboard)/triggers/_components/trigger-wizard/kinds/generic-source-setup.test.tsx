import { describe, expect, it, vi } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { GenericSourceSetup } from './generic-source-setup';
import { EMPTY_GENERIC_DRAFT, type GenericSourceDraft } from '../../../_lib/generic-source';

/** The setup with a draft, reporting every change into the returned spy. */
function renderSetup(draft: GenericSourceDraft) {
  const onChange = vi.fn();
  render(
    <GenericSourceSetup draft={draft} onChange={onChange} secret="" onSecretChange={() => {}} />,
  );
  return onChange;
}

const BEARER: GenericSourceDraft = { ...EMPTY_GENERIC_DRAFT, method: 'bearer' };
const eventIdGroup = () => screen.getByRole('group', { name: 'Event id location' });

describe('the event id setting on a new generic source', () => {
  it('asks where the id of an event sits, beside the event type, and says why it matters', () => {
    renderSetup(BEARER);
    expect(eventIdGroup()).toBeInTheDocument();
    expect(screen.getByRole('group', { name: 'Event type location' })).toBeInTheDocument();
    expect(screen.getByText(/a repeat of the first, not a second event/)).toBeInTheDocument();
  });

  it('names the field of the body before the header', () => {
    renderSetup(BEARER);
    const options = within(eventIdGroup())
      .getAllByRole('button')
      .map((b) => b.textContent);
    expect(options).toEqual(['None', 'Payload field', 'Header']);
  });

  it('takes a field of the body', async () => {
    const onChange = renderSetup(BEARER);
    await userEvent.click(within(eventIdGroup()).getByRole('button', { name: 'Payload field' }));
    expect(onChange).toHaveBeenCalledWith(
      expect.objectContaining({ eventIdLocation: 'path', eventIdKey: '' }),
    );
  });

  it('says that a header is not covered by the signature, where the body is signed', () => {
    const signed = {
      ...EMPTY_GENERIC_DRAFT,
      method: 'hmac_sha256' as const,
      header: 'X-Signature',
    };
    renderSetup({ ...signed, eventIdLocation: 'header', eventIdKey: 'X-Webhook-Id' });
    expect(screen.getByLabelText('Event id header')).toHaveValue('X-Webhook-Id');
    expect(screen.getByText(/not covered by the signature/)).toBeInTheDocument();
    expect(screen.getByText(/the body still stands for the event here/)).toBeInTheDocument();
  });

  it('says that the id must be unique for the life of the source, wherever it sits', () => {
    renderSetup({ ...BEARER, eventIdLocation: 'path', eventIdKey: 'id' });
    expect(screen.getByText(/an id of its own, for the life of this source/)).toBeInTheDocument();
    expect(screen.getByText(/a repeat of the event that first carried it/)).toBeInTheDocument();
    expect(
      screen.getByText(/carries something else is kept, and can be replayed/),
    ).toBeInTheDocument();
  });

  it('says nothing about reusing an id while the setting is off', () => {
    renderSetup(BEARER);
    expect(screen.queryByText(/for the life of this source/)).toBeNull();
  });

  it('claims no signature on a bearer source, which has none', () => {
    renderSetup({ ...BEARER, eventIdLocation: 'header', eventIdKey: 'X-Webhook-Id' });
    expect(screen.queryByText(/not covered by the signature/)).toBeNull();
    expect(screen.queryByText(/covered by the signature, so use it/)).toBeNull();
  });

  it('is not offered for Standard Webhooks, which names each event by its signed webhook-id', () => {
    renderSetup({ ...EMPTY_GENERIC_DRAFT, method: 'standard_webhooks' });
    expect(screen.queryByRole('group', { name: 'Event id location' })).toBeNull();
  });

  it('clears a chosen event id when the method becomes Standard Webhooks', async () => {
    const onChange = renderSetup({ ...BEARER, eventIdLocation: 'path', eventIdKey: 'id' });
    await userEvent.click(screen.getByRole('radio', { name: /Standard Webhooks/ }));
    expect(onChange).toHaveBeenCalledWith(
      expect.objectContaining({
        method: 'standard_webhooks',
        eventIdLocation: 'none',
        eventIdKey: '',
      }),
    );
  });
});

describe('the fields of the chosen verification method', () => {
  const labels = ['Signature header', 'Token header', 'User name', 'Timestamp header'];
  const shown = () => labels.filter((l) => screen.queryByLabelText(new RegExp(l)) !== null);

  it.each([
    ['bearer', { method: 'bearer' as const }, ['Token header']],
    ['basic', { method: 'basic' as const }, ['User name']],
    ['hmac_sha256', { method: 'hmac_sha256' as const }, ['Signature header']],
    [
      'hmac_sha256 with a signed timestamp',
      { method: 'hmac_sha256' as const, signsTimestamp: true },
      ['Signature header', 'Timestamp header'],
    ],
    ['standard_webhooks', { method: 'standard_webhooks' as const }, []],
  ])('shows only those of %s', (_, patch, expected) => {
    renderSetup({ ...EMPTY_GENERIC_DRAFT, ...patch });
    expect(shown()).toEqual(expected);
  });

  it('switches the signed timestamp on', async () => {
    const onChange = renderSetup({ ...EMPTY_GENERIC_DRAFT, method: 'hmac_sha256' });
    const group = screen.getByRole('group', { name: 'Signed timestamp' });
    await userEvent.click(within(group).getByRole('button', { name: 'In a header' }));
    expect(onChange).toHaveBeenCalledWith(expect.objectContaining({ signsTimestamp: true }));
  });
});

describe('the setup of an alert source', () => {
  it('shows the document to send, and neither event type nor attribution', () => {
    render(
      <GenericSourceSetup
        alert
        draft={{ ...EMPTY_GENERIC_DRAFT, method: 'bearer' }}
        onChange={() => {}}
        secret=""
        onSecretChange={() => {}}
      />,
    );
    expect(screen.getByText('What the tool sends')).toBeInTheDocument();
    expect(eventIdGroup()).toBeInTheDocument();
    expect(screen.queryByRole('group', { name: 'Event type location' })).toBeNull();
    expect(screen.queryByRole('button', { name: /Attribution/ })).toBeNull();
  });
});

describe('a Google ID token on a new source', () => {
  const GOOGLE: GenericSourceDraft = {
    ...EMPTY_GENERIC_DRAFT,
    method: 'google_id_token',
    eventIdLocation: 'path',
  };

  it('asks for the audience, the account and the id, and for no secret', () => {
    renderSetup(GOOGLE);
    expect(screen.getByLabelText(/Audience/)).toBeInTheDocument();
    expect(screen.getByLabelText(/Service account/)).toBeInTheDocument();
    expect(screen.getByLabelText('Event id field')).toHaveAttribute(
      'placeholder',
      'message.messageId',
    );
    expect(screen.queryByText(/signing secret/i)).toBeNull();
    const options = within(eventIdGroup())
      .getAllByRole('button')
      .map((b) => b.textContent);
    expect(options).toEqual(['Payload field', 'Header']);
  });

  it('opens the event id field when chosen', async () => {
    const onChange = renderSetup({ ...EMPTY_GENERIC_DRAFT, method: 'hmac_sha256' });
    await userEvent.click(screen.getByRole('radio', { name: /Google ID token/ }));
    expect(onChange).toHaveBeenCalledWith(
      expect.objectContaining({ method: 'google_id_token', eventIdLocation: 'path' }),
    );
  });

  it.each([
    ['closes an empty event id field', '', 'none'],
    ['keeps a named one', 'message.messageId', 'path'],
  ])('%s when another method is chosen', async (_, eventIdKey, eventIdLocation) => {
    const onChange = renderSetup({ ...GOOGLE, eventIdKey });
    await userEvent.click(screen.getByRole('radio', { name: /Bearer token/ }));
    expect(onChange).toHaveBeenCalledWith(
      expect.objectContaining({ method: 'bearer', eventIdLocation, eventIdKey }),
    );
  });
});

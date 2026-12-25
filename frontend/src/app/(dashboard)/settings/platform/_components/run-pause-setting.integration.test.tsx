/** Integration tests for the pause of new runs in the settings, with the BFF served by MSW. */
import { beforeEach, describe, expect, it } from 'vitest';
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { NO_PAUSE, PAUSED } from './platform-settings-mock-data';
import { RunPauseCard } from './run-pause-setting';

let pause = NO_PAUSE;
let writes: unknown[] = [];

beforeEach(() => {
  pause = NO_PAUSE;
  writes = [];
  server.use(
    http.get('/api/run-pause', () => HttpResponse.json({ data: pause })),
    http.put('/api/run-pause', async ({ request }) => {
      writes.push(await request.json());
      pause = PAUSED;
      return HttpResponse.json({ data: pause });
    }),
    http.delete('/api/run-pause', () => {
      writes.push('end');
      pause = NO_PAUSE;
      return HttpResponse.json({ data: pause });
    }),
  );
});

describe('RunPauseCard', () => {
  it('pauses for two hours unless told otherwise, says what is at work, and ends', async () => {
    renderWithProviders(<RunPauseCard editable />);
    const start = await screen.findByRole('button', { name: 'Pause new runs' });
    expect(start).toBeDisabled();
    await userEvent.type(screen.getByLabelText('Reason'), 'Deployment of version 1.4');
    await userEvent.click(start);
    expect(await screen.findByText(/^Paused until .*: Deployment of version 1\.4$/)).toBeVisible();
    expect(screen.getByText('2 runs are still at work.')).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: 'End the pause' }));
    expect(await screen.findByRole('button', { name: 'Pause new runs' })).toBeDisabled();
    expect(writes).toEqual([{ reason: 'Deployment of version 1.4', minutes: 120 }, 'end']);
  });

  it('keeps what was typed when the pause is refused, and says why', async () => {
    server.use(
      http.put('/api/run-pause', () =>
        HttpResponse.json(
          { code: 'forbidden', message: 'only a person can pause new runs' },
          { status: 403 },
        ),
      ),
    );
    renderWithProviders(<RunPauseCard editable />);
    await userEvent.type(await screen.findByLabelText('Reason'), 'Deployment');
    await userEvent.click(screen.getByRole('button', { name: 'Pause new runs' }));
    expect(await screen.findByText('Only a person can pause new runs')).toBeVisible();
    expect(screen.getByLabelText('Reason')).toHaveValue('Deployment');
  });

  it('says that the pause could not be read, and offers no button that guesses', async () => {
    server.use(http.get('/api/run-pause', () => HttpResponse.json({}, { status: 502 })));
    renderWithProviders(<RunPauseCard editable />);
    expect(await screen.findByText(/Request failed \(502\)/)).toBeVisible();
    expect(screen.queryByRole('button')).toBeNull();
  });

  it('shows a reader the pause and no button', async () => {
    pause = PAUSED;
    renderWithProviders(<RunPauseCard editable={false} />);
    expect(await screen.findByText(/^Paused until/)).toBeVisible();
    expect(screen.queryByRole('button')).toBeNull();
  });
});

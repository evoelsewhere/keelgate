import { describe, expect, it } from 'vitest';
import { headerRow } from '@keelgate/components/header-rows';
import { CONSOLE_SERVER_ITEM as saved } from './mcp-mock-data';
import {
  changeBody,
  destinationOf,
  formOfServer,
  nameFrom,
  serverProblems,
  testPlan,
} from './server-form';

describe('destinationOf', () => {
  it('compares scheme, host and port, not the path', () => {
    expect(destinationOf('https://MCP.example/a')).toBe(destinationOf('https://mcp.example:443/b'));
    expect(destinationOf('http://mcp.example')).not.toBe(destinationOf('https://mcp.example'));
    expect(destinationOf('https://mcp.example:8443')).not.toBe(
      destinationOf('https://mcp.example'),
    );
  });
});

describe('serverProblems', () => {
  it('keeps a stored credential for a new path', () => {
    const form = { ...formOfServer(saved), endpoint: 'https://mcp.tracker.example/v2' };
    expect(serverProblems(form, saved).auth).toBeNull();
  });

  it.each([
    ['a new host', 'https://other.example/mcp', 'Authorization'],
    ['a new header name', saved.endpoint, 'X-Api-Key'],
  ])('asks for the value again after %s', (_case, endpoint, header) => {
    const form = { ...formOfServer(saved), endpoint, auth: [headerRow(header, 'Bearer ')] };
    expect(serverProblems(form, saved).auth).toBe('Enter the value of each credential header.');
  });
});

describe('testPlan', () => {
  it('tests the saved server when nothing changed', () => {
    expect(testPlan(formOfServer(saved), saved)).toEqual({
      body: { server: 'tracker' },
      saved: true,
      leftOut: false,
    });
  });

  it('never sends changed fields with the stored credential', () => {
    const form = { ...formOfServer(saved), endpoint: 'https://other.example/mcp' };
    expect(testPlan(form, saved)).toEqual({
      body: { server: 'tracker' },
      saved: true,
      leftOut: true,
    });
  });

  it('tests the typed values once the credential is typed again', () => {
    const form = {
      ...formOfServer(saved),
      auth: [headerRow('Authorization', 'Bearer ', 'example-value')],
    };
    expect(testPlan(form, saved)).toMatchObject({
      saved: false,
      body: {
        endpoint: saved.endpoint,
        auth_headers: [{ name: 'Authorization', prefix: 'Bearer ', value: 'example-value' }],
      },
    });
  });
});

describe('bodies', () => {
  it('sends an untouched credential header with no value, which keeps it', () => {
    expect(changeBody(formOfServer(saved), 2)).toMatchObject({
      version: 2,
      auth_headers: [{ name: 'Authorization', prefix: 'Bearer ', value: '' }],
      reintrospect_interval_seconds: 900,
    });
  });

  it('derives the name from the display name', () => {
    expect(nameFrom('  Issue Tracker (EU) ')).toBe('issue-tracker-eu');
  });
});

describe('how often the tools are read again', () => {
  it('goes back to 15 minutes when the field is emptied', () => {
    const form = formOfServer({ ...saved, reintrospect_interval_seconds: 3600 });
    expect(form.minutes).toBe('60');
    expect(changeBody(form, 3)).toMatchObject({ reintrospect_interval_seconds: 3600 });
    // A PATCH that leaves the field out keeps the hour.
    expect(changeBody({ ...form, minutes: '' }, 3)).toMatchObject({
      reintrospect_interval_seconds: 900,
    });
  });
});

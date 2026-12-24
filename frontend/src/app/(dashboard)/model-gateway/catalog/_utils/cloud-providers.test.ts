import { describe, expect, it } from 'vitest';
import {
  credentialBody,
  credentialProblems,
  EMPTY_CREDENTIAL,
  emptySettings,
  filledHeaders,
  headerProblems,
  readServiceAccount,
  secretsOf,
  settingsBlock,
  settingsProblems,
  WRONG_KEY_FILE,
  type CloudSettings,
} from './cloud-providers';
import { choicePreset, familyFor } from './providers';
import type { ProviderStatusWire } from '../../_services/catalog-server';

const settings = (next: Partial<CloudSettings>): CloudSettings => ({ ...emptySettings(), ...next });

const account = JSON.stringify({
  type: 'service_account',
  project_id: 'made-up-project',
  client_email: 'gateway@made-up-project.example',
  private_key: 'not a key\nmarker-marker-marker-marker\n',
});

describe('cloud settings', () => {
  it('takes a region code and refuses anything that could change the host', () => {
    for (const region of ['us-east-1', 'eu-central-1', 'us-gov-west-1', 'ap-southeast-2']) {
      expect(settingsProblems('bedrock', settings({ region })).region).toBeUndefined();
    }
    for (const region of ['', 'example.com/x', 'US-EAST-1', 'us-east', 'us-east-1.example.com']) {
      expect(settingsProblems('bedrock', settings({ region })).region).toBeDefined();
    }
  });

  it('checks a role, a location and a project', () => {
    const bedrock = settings({ region: 'us-east-1', roleArn: 'role/name' });
    expect(settingsProblems('bedrock', bedrock).roleArn).toBeDefined();
    expect(
      settingsProblems(
        'vertexai',
        settings({ location: 'us/central', anthropicLocation: 'A', projectId: 'No' }),
      ),
    ).toMatchObject({
      location: expect.any(String),
      anthropicLocation: expect.any(String),
      projectId: expect.any(String),
    });
    expect(settingsProblems('vertexai', settings({ location: 'global' }))).toEqual({});
  });

  it('takes https endpoints only, with nothing before the host or after the path', () => {
    for (const endpoint of [
      'http://a.example',
      'https://u:p@a.example',
      'https://a.example?x=1',
      'https://a.example#x',
      'a.example',
    ]) {
      expect(settingsProblems('azure', settings({ endpoint })).endpoint).toBeDefined();
    }
    expect(settingsProblems('azure', settings({ endpoint: 'https://a.example' }))).toEqual({});
  });

  it('builds the block of a preset without the fields left empty', () => {
    expect(settingsBlock('bedrock', settings({ region: ' us-east-1 ' }))).toEqual({
      bedrock: { region: 'us-east-1' },
    });
    expect(settingsBlock('azure', settings({ endpoint: 'https://a.example' }))).toEqual({
      azure: { endpoint: 'https://a.example', api_version: '2024-10-21' },
    });
    expect(settingsBlock('anthropic', settings({ region: 'us-east-1' }))).toEqual({});
  });
});

describe('cloud credentials', () => {
  it('reads only a service account key', () => {
    expect(readServiceAccount(account)).toEqual({
      projectId: 'made-up-project',
      clientEmail: 'gateway@made-up-project.example',
    });
    for (const text of ['', 'x', '{}', '[]', 'null', '{"type":"authorized_user"}']) {
      expect(readServiceAccount(text)).toBeNull();
    }
    expect(
      credentialProblems('vertexai', { ...EMPTY_CREDENTIAL, serviceAccountKey: '{}' }),
    ).toEqual({ serviceAccountKey: WRONG_KEY_FILE });
  });

  it('sends the credential in the shape of its preset', () => {
    const c = {
      apiKey: 'a',
      accessKeyId: 'b',
      secretAccessKey: 'c',
      serviceAccountKey: account,
    };
    expect(credentialBody('azure', c)).toEqual({ api_key: 'a' });
    expect(credentialBody('bedrock', c)).toEqual({
      aws_key: { access_key_id: 'b', secret_access_key: 'c' },
    });
    expect(credentialBody('vertexai', c)).toEqual({ service_account_key: account });
    expect(credentialBody('bedrock', EMPTY_CREDENTIAL)).toEqual({});
  });

  it('lists every secret of a body, down to a line of a private key', () => {
    expect(secretsOf({ aws_key: { access_key_id: 'b', secret_access_key: 'c' } })).toEqual([
      'b',
      'c',
    ]);
    expect(secretsOf({ service_account_key: account })).toContain('marker-marker-marker-marker');
  });
});

describe('extra headers', () => {
  const row = (name: string, value = 'v') => ({ name, value });

  it('says at each row what the gateway would refuse', () => {
    const [ok, reserved, spaced, repeated, control, long, unnamed, empty] = headerProblems([
      row('anthropic-beta'),
      row('Authorization'),
      row('two words'),
      row('Anthropic-Beta'),
      row('x-a', 'line\nbreak'),
      row('x-b', 'v'.repeat(1025)),
      row(''),
      row('', ''),
    ]);
    expect(ok).toBeUndefined();
    expect(reserved).toMatch(/gateway sets Authorization itself/);
    expect(spaced).toMatch(/no spaces/);
    expect(repeated).toMatch(/listed twice/);
    expect(control).toMatch(/plain text/);
    expect(long).toMatch(/plain text/);
    expect(unnamed).toMatch(/Enter the name/);
    expect(empty).toBeUndefined();
  });

  it('holds at most twenty, not counting empty rows', () => {
    const rows = Array.from({ length: 21 }, (_, i) => row(`x-${i}`));
    expect(headerProblems(rows)[20]).toMatch(/at most 20/);
    expect(filledHeaders([row(' x-a '), row('', '')])).toEqual([{ name: 'x-a', value: 'v' }]);
  });
});

describe('the cards and the family', () => {
  const base: ProviderStatusWire = {
    name: 'bedrock:aws',
    resource: 'aws',
    type: 'bedrock',
    preset: 'bedrock',
    credential_mode: 'secret',
    status: 'ready',
    model_count: 0,
  };

  it('keeps each cloud as its own preset', () => {
    for (const choice of ['bedrock', 'vertexai', 'azure'] as const) {
      expect(choicePreset(choice)).toBe(choice);
    }
    expect(choicePreset('openrouter')).toBe('compatible');
  });

  it("gives a cloud model its vendor's family", () => {
    expect(familyFor(base, 'anthropic')).toBe('anthropic');
    expect(familyFor(base, 'unknown')).toBe('aws');
    expect(familyFor(base)).toBe('aws');
    expect(familyFor({ ...base, type: 'compatible', preset: 'compatible' }, 'meta')).toBe('aws');
  });
});

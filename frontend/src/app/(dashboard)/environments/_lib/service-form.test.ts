import { describe, expect, it } from 'vitest';
import type { TeamService } from '@keelgate/shared/api';
import {
  advancedSummary,
  changedSpec,
  EMPTY_SERVICE,
  fromImage,
  serviceForm,
  withImage,
} from './service-form';

const check = { image: 'r.example/q:1', digest: 'sha256:0' };

describe('the form of a service', () => {
  it('takes from the image only what a service may be given', () => {
    expect(fromImage({ ...check, user: 'postgres', command: ['a\nb'] })).toMatchObject({
      user: '1000:1000',
      command: '',
      port: '',
    });
    expect(fromImage({ ...check, user: '0:0' }).user).toBe('1000:1000');
    expect(fromImage({ ...check, user: '999', ports: [80, 81, 82] })).toMatchObject({
      user: '999:999',
      port: '80',
      alsoPorts: '81, 82',
    });
  });

  it('keeps what a person changed when another image is checked', () => {
    const first = { ...check, ports: [5432], volumes: ['/data'] };
    const filled = { ...withImage(EMPTY_SERVICE, first), volumes: '/mine' };
    const next = withImage(filled, { ...check, ports: [6379] }, fromImage(first));
    expect(next.port).toBe('6379');
    expect(next.volumes).toBe('/mine');
  });

  it('sends only what was changed, so that nothing it cannot show is lost', () => {
    const service: TeamService = {
      name: 'cache',
      software: 'custom/cache',
      digest: 'sha256:0',
      version: 3,
      registry_host: 'r.example',
      image: 'r.example/cache:1',
      description: 'A cache',
      usage: 'Use it.',
      port: 6379,
      user: '999:999',
      command: ['sh', '-c', 'set -e\n  exec cache', '--save', ''],
      env: { BANNER: ' two\nlines ' },
      memory: '128Mi',
      start_seconds: 30,
    };
    const form = serviceForm(service);
    expect(changedSpec(form, service)).toEqual({});
    expect(changedSpec({ ...form, description: 'Our cache', tmpfs: '/tmp' }, service)).toEqual({
      description: 'Our cache',
      tmpfs: ['/tmp'],
    });
    expect(changedSpec({ ...form, env: '' }, service)).toEqual({ env: {} });
  });

  it('says the advanced values in one line', () => {
    expect(advancedSummary(EMPTY_SERVICE)).toBe(
      "Runs as 1000:1000, 512Mi, 60 s to start, the image's command, 1 writable folder, no variables",
    );
  });
});

// The form of a team's own service: its text fields and the request they make.

import type { TeamService, TeamServiceSpec } from '@keelgate/shared/api';

export interface ServiceForm {
  image: string;
  description: string;
  usage: string;
  port: string;
  alsoPorts: string;
  user: string;
  memory: string;
  startSeconds: string;
  /** One argument a line. */
  command: string;
  /** "NAME=value" a line. */
  env: string;
  variables: string;
  /** One folder a line. */
  volumes: string;
  tmpfs: string;
}

export const EMPTY_SERVICE: ServiceForm = {
  image: '',
  description: '',
  usage: '',
  port: '',
  alsoPorts: '',
  user: '1000:1000',
  memory: '512Mi',
  startSeconds: '60',
  command: '',
  env: '',
  variables: '',
  volumes: '',
  tmpfs: '/tmp',
};

const lines = (text: string) =>
  text
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean);

const pairs = (text: string) =>
  Object.fromEntries(
    lines(text).map((line) => {
      const at = line.indexOf('=');
      return at < 0 ? [line, ''] : [line.slice(0, at).trim(), line.slice(at + 1)];
    }),
  );

const pairText = (values: Record<string, string> = {}) =>
  Object.entries(values)
    .map(([name, value]) => `${name}=${value}`)
    .join('\n');

export function serviceForm(service: TeamService): ServiceForm {
  return {
    image: service.image,
    description: service.description,
    usage: service.usage,
    port: String(service.port),
    alsoPorts: (service.also_ports ?? []).join(', '),
    user: service.user,
    memory: service.memory,
    startSeconds: String(service.start_seconds),
    command: (service.command ?? []).join('\n'),
    env: pairText(service.env),
    variables: pairText(service.variables),
    volumes: (service.volumes ?? []).join('\n'),
    tmpfs: (service.tmpfs ?? []).join('\n'),
  };
}

/** The whole spec, so that an emptied field is emptied. A number that is none is sent as 0. */
export function serviceSpec(form: ServiceForm): TeamServiceSpec {
  return {
    image: form.image.trim(),
    description: form.description.trim(),
    usage: form.usage.trim(),
    port: Number(form.port) || 0,
    also_ports: form.alsoPorts
      .split(/[,\s]+/)
      .filter(Boolean)
      .map((port) => Number(port) || 0),
    user: form.user.trim(),
    memory: form.memory.trim(),
    start_seconds: Number(form.startSeconds) || 0,
    command: lines(form.command),
    env: pairs(form.env),
    variables: pairs(form.variables),
    volumes: lines(form.volumes),
    tmpfs: lines(form.tmpfs),
  };
}

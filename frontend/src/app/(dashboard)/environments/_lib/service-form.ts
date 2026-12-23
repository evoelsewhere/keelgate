// The form of a team's own service: its text fields and the request they make.

import { deriveSlug } from '@keelgate/lib/slug';
import type { TeamService, TeamServiceCheck, TeamServiceSpec } from '@keelgate/shared/api';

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

/** The field of a service that each field of the form makes. */
const FIELD: Record<keyof ServiceForm, keyof TeamServiceSpec> = {
  image: 'image',
  description: 'description',
  usage: 'usage',
  port: 'port',
  alsoPorts: 'also_ports',
  user: 'user',
  memory: 'memory',
  startSeconds: 'start_seconds',
  command: 'command',
  env: 'env',
  variables: 'variables',
  volumes: 'volumes',
  tmpfs: 'tmpfs',
};

/**
 * What a change of a service sends: the fields the person changed. A field left out keeps its value,
 * also one the form cannot hold as it is, such as an empty argument or a script of several lines.
 */
export function changedSpec(form: ServiceForm, service: TeamService): Partial<TeamServiceSpec> {
  const before = serviceForm(service);
  const changed = (Object.keys(FIELD) as (keyof ServiceForm)[])
    .filter((key) => form[key] !== before[key])
    .map((key) => FIELD[key]);
  return Object.fromEntries(
    Object.entries(serviceSpec(form)).filter(([field]) =>
      changed.includes(field as keyof TeamServiceSpec),
    ),
  );
}

/** The repository's last part, without a tag or digest. */
export const suggestedName = (reference: string) =>
  deriveSlug(reference.split('@')[0]!.split('/').pop()!.split(':')[0]!);

/** "uid:gid" of an image's user that is a number other than root, else none. */
function userOf(user = ''): string | undefined {
  const [, uid, gid = uid] = /^([1-9]\d*)(?::([1-9]\d*))?$/.exec(user) ?? [];
  return uid && `${uid}:${gid}`;
}

/** The arguments as the field holds them, none when a line could not hold one of them as it is. */
const commandText = (command: string[] = []) =>
  command.every((arg) => arg !== '' && arg === arg.trim() && !arg.includes('\n'))
    ? command.join('\n')
    : '';

/** The fields a check can fill, with what the image says or the default of the form. */
export function fromImage(check: TeamServiceCheck) {
  const [port, ...others] = check.ports ?? [];
  return {
    port: port ? String(port) : EMPTY_SERVICE.port,
    alsoPorts: others.join(', '),
    user: userOf(check.user) ?? EMPTY_SERVICE.user,
    command: commandText(check.command),
    volumes: (check.volumes ?? []).join('\n'),
  };
}

export type ImageValues = ReturnType<typeof fromImage>;

/**
 * The form with what the image says, in the fields a person has not changed: those that hold the
 * default or what the check before had filled in.
 */
export function withImage(form: ServiceForm, check: TeamServiceCheck, before?: ImageValues) {
  const next = { ...form };
  for (const [key, value] of Object.entries(fromImage(check)) as [keyof ImageValues, string][]) {
    if (form[key] === EMPTY_SERVICE[key] || form[key] === before?.[key]) next[key] = value;
  }
  return next;
}

const count = (n: number, noun: string) => `${n || 'no'} ${noun}${n === 1 ? '' : 's'}`;

/** The advanced values in force, in one line. */
export function advancedSummary(form: ServiceForm): string {
  const spec = serviceSpec(form);
  const command = (spec.command ?? []).join(' ');
  const folders = (spec.volumes ?? []).length + (spec.tmpfs ?? []).length;
  const variables = Object.keys({ ...spec.env }).length + Object.keys({ ...spec.variables }).length;
  return [
    `Runs as ${spec.user || 'nobody yet'}`,
    spec.memory || 'no memory limit',
    `${spec.start_seconds} s to start`,
    command
      ? `command ${command.length > 30 ? `${command.slice(0, 30)}…` : command}`
      : "the image's command",
    count(folders, 'writable folder'),
    count(variables, 'variable'),
  ].join(', ');
}

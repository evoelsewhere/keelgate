// An environment's size, image problem and connections in the words the screens use.

import type { Connector, EnvironmentSize } from '@keelgate/shared/api';
import { plural } from '@keelgate/utils';

const UNITS: Record<string, string> = { Mi: 'MB', Gi: 'GB', Ti: 'TB' };

/** "8Gi" reads as "8 GB"; a quantity in another unit stays as it was saved. */
const amount = (quantity: string) =>
  quantity.replace(/^([0-9.]+)(Mi|Gi|Ti)$/, (_, n: string, unit: string) => `${n} ${UNITS[unit]}`);

/** "500m" of CPU is half a CPU. */
const cpus = (cpu: string) => (/^\d+m$/.test(cpu) ? String(Number(cpu.slice(0, -1)) / 1000) : cpu);

/** "4 CPU, 8 GB, 20 GB disk". */
export function sizeWords(size: EnvironmentSize): string {
  return [
    size.cpu && `${cpus(size.cpu)} CPU`,
    size.memory && amount(size.memory),
    size.disk && `${amount(size.disk)} disk`,
  ]
    .filter(Boolean)
    .join(', ');
}

/** A few words for why an image cannot start a sandbox; the platform's message says the rest. */
export function imageWarning(problem: string): string {
  if (/runs as (user "(0|root|)"|uid 0\b|root)/i.test(problem)) return 'Runs as root';
  if (/runs as/i.test(problem)) return 'Runs as the wrong user';
  if (/keelgate-sandbox-base|base image|base label|\.base label/i.test(problem)) {
    return 'Not built on the base image';
  }
  if (/not registered/i.test(problem)) return 'Not registered';
  return 'Cannot be used';
}

/** The host `*` lets agents reach every host; `*.example.com` does not. */
export const opensAnyHost = (hosts: string[]) => hosts.includes('*');

/** "github (2 resources)". */
export function connectionWords(connector: Connector): string {
  const limited = connector.resources?.length ?? 0;
  return limited === 0
    ? connector.connection
    : `${connector.connection} (${plural(limited, 'resource', 'resources')})`;
}

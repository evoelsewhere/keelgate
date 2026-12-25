import type { Connector } from '@keelgate/shared/api';

/**
 * Why these grants cannot be saved yet, or undefined. The API takes no
 * repositories for all of them, so a form holds "Selected" with nothing added
 * as an empty list and saves it for neither.
 */
export function connectorProblem(connectors: Connector[]): string | undefined {
  const open = connectors.find((c) => c.resources?.length === 0);
  return open && `Add a repository under ${open.connection}, or choose all of them.`;
}

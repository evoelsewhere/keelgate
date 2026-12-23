'use client';

/**
 * The one source of the address of the API, which is not the console's. The server reads it from
 * the install's setting and hands it down with the brand, so the first paint already has it.
 */
import { createContext, useContext, useSyncExternalStore, type ReactNode } from 'react';

const ApiHostContext = createContext<string | null>(null);

export interface ApiHostProviderProps {
  /** `host[:port]`; null when the install names none. */
  apiHost: string | null;
  children: ReactNode;
}

export function ApiHostProvider({ apiHost, children }: ApiHostProviderProps) {
  return <ApiHostContext.Provider value={apiHost}>{children}</ApiHostContext.Provider>;
}

const subscribeNoop = () => () => {};
const derivedHost = () => `api.${window.location.host}`;
const unknownHost = () => null;

/**
 * The `host[:port]` of the API. Without a setting it is `api.<console host>`, which only the
 * browser can say, so it is null while the server renders.
 */
export function useApiHost(): string | null {
  const configured = useContext(ApiHostContext);
  const derived = useSyncExternalStore(subscribeNoop, derivedHost, unknownHost);
  return configured ?? derived;
}

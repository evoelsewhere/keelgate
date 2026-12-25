// Tells the agents list that the builder made an agent. The builder opens over any page from the
// dashboard layout, so the two share no parent that could pass it down.

const AGENT_CREATED = 'agent-created';

export function announceAgentCreated(): void {
  window.dispatchEvent(new Event(AGENT_CREATED));
}

/** Calls `listener` for each agent made, until the returned function is called. */
export function onAgentCreated(listener: () => void): () => void {
  window.addEventListener(AGENT_CREATED, listener);
  return () => window.removeEventListener(AGENT_CREATED, listener);
}

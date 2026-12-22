// What a connection is, in words, from the adapter that signs its requests.

const ADAPTER_LABELS: Record<string, string> = {
  github_app: 'GitHub App',
  kubernetes: 'Kubernetes',
  apikey: 'API key',
  slack_bot: 'Slack',
};

/** The adapter in words, or its own identifier when it has none here. */
export function adapterLabel(adapter: string): string {
  return ADAPTER_LABELS[adapter] ?? adapter;
}

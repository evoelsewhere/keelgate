/** What the console knows about creating a GitHub App. */

/** Mirrors the permissions of the App manifest that keelgate-agents builds. */
export const APP_PERMISSIONS: { label: string; value: string }[] = [
  { label: 'Metadata (read)', value: 'See the names and basic details of the repositories.' },
  { label: 'Contents (write)', value: 'Read the code, and push commits and branches.' },
  { label: 'Pull requests (write)', value: 'Open, review and comment on pull requests.' },
  { label: 'Issues (write)', value: 'Read, open and comment on issues.' },
  { label: 'Commit statuses (write)', value: 'Show on a commit how an agent run went.' },
  { label: 'Checks (read)', value: 'See the results of checks on a commit.' },
  { label: 'Actions (read)', value: 'See workflow runs and their logs.' },
];

export function integrationNameProblem(name: string): string | null {
  if (!name) return 'Enter a name.';
  // The limits of keelgate-agents. `setups` is a route under /integrations.
  if (name.length > 52 || !/^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/.test(name)) {
    return 'Use up to 52 lower-case letters, digits and hyphens. Start and end with a letter or digit.';
  }
  if (name === 'setups') return 'This name is taken. Choose another one.';
  return null;
}

export function organizationProblem(organization: string): string | null {
  if (!organization) return 'Enter the name of the organization.';
  if (!/^[A-Za-z0-9]([A-Za-z0-9-]{0,37}[A-Za-z0-9])?$/.test(organization)) {
    return 'Enter the name as it shows in the address on GitHub, such as acme.';
  }
  return null;
}

/** Where a person finds the Apps of an owner, to delete one. */
export function appsAddress(organization: string): string {
  return organization
    ? `https://github.com/organizations/${encodeURIComponent(organization)}/settings/apps`
    : 'https://github.com/settings/apps';
}

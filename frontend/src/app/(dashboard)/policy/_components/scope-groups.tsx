'use client';

/**
 * @tier 3 — policy-scoped. A list of scopes by resource: one line of it for a row, and all of it,
 * each scope with its copy control, for a dialog.
 */

import { Button, FactList, Icon, SectionLabel, Stack, Text, useCopy } from '@keelgate/hades';
import { useIsWide } from '@keelgate/components';
import { groupScopes } from '../_utils/scope-groups';

/**
 * The first resources of a list, one a line as "agents: read, write", then how many scopes are not
 * shown.
 */
export function ScopeSummary({
  scopes,
  resources = 2,
}: {
  scopes: readonly string[];
  resources?: number;
}) {
  if (scopes.length === 0)
    return (
      <Text size="supporting" color="muted">
        None
      </Text>
    );
  const shown = groupScopes(scopes).slice(0, resources);
  const rest =
    new Set(scopes).size - shown.reduce((count, group) => count + group.actions.length, 0);
  return (
    <Stack gap="tight" minWidth="none" title={scopes.join('\n')}>
      {shown.map((group, index) => (
        <Stack key={group.resource} direction="horizontal" gap="snug" minWidth="none">
          <Stack minWidth="none">
            <Text size="caption" mono truncate>
              <Text as="span" size="caption" mono color="muted">
                {group.resource}:
              </Text>{' '}
              {group.actions.map((a) => a.action).join(', ')}
            </Text>
          </Stack>
          {rest > 0 && index === shown.length - 1 && (
            <Stack shrink={false}>
              <Text size="caption" color="muted">
                +{rest}
              </Text>
            </Stack>
          )}
        </Stack>
      ))}
    </Stack>
  );
}

function CopyScope({ scope, action }: { scope: string; action: string }) {
  const { status, copy } = useCopy(scope);
  return (
    <Button size="xs" variant="ghost" aria-label={`Copy ${scope}`} title={scope} onClick={copy}>
      <Text as="span" size="caption" mono>
        {action}
      </Text>
      <Icon
        name={status === 'copied' ? 'check' : status === 'failed' ? 'circle-x' : 'copy'}
        size="2xs"
        color="subtle"
        label=""
      />
    </Button>
  );
}

/** Every scope, grouped by resource, each copied exactly, and all of them at once. */
export function ScopeGroups({ scopes }: { scopes: readonly string[] }) {
  const { status, copy } = useCopy(scopes.join('\n'));
  const wide = useIsWide();
  return (
    <Stack gap="snug">
      <Stack direction="horizontal" align="center" justify="between" gap="snug">
        <SectionLabel>Scopes</SectionLabel>
        {scopes.length > 0 && (
          <Button size="xs" variant="outline" onClick={copy}>
            {status === 'copied' ? 'Copied' : status === 'failed' ? 'Could not copy' : 'Copy all'}
          </Button>
        )}
      </Stack>
      {scopes.length === 0 ? (
        <Text size="supporting" color="muted">
          None
        </Text>
      ) : (
        <FactList
          stacked={!wide}
          facts={groupScopes(scopes).map((group) => ({
            label: group.resource,
            value: (
              // The margin takes the buttons' padding back, so the scopes are level with the facts.
              <Stack
                direction="horizontal"
                gap="tight"
                wrap
                style={{ marginInlineStart: 'calc(var(--spacing) * -3)' }}
              >
                {group.actions.map((a) => (
                  <CopyScope key={a.scope} scope={a.scope} action={a.action} />
                ))}
              </Stack>
            ),
          }))}
        />
      )}
    </Stack>
  );
}

'use client';

/** @tier 3 — model-gateway-scoped. Promote to src/components/ if a second feature needs this. */
import { useEffect, useState } from 'react';
import {
  Alert,
  Button,
  Combobox,
  ComboboxEmpty,
  ComboboxGroup,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
  Icon,
  IconTile,
  Stack,
  Text,
} from '@keelgate/hades';
import { brandIcon } from '@keelgate/components';
import {
  LISTED_GROUPS,
  listedHost,
  loadListedProviders,
  OWN_ENDPOINT,
  providerInitials,
  type ListedProvider,
} from '../../_utils/evo-providers';

/** The mark of a listed provider, or its initials. */
export function ListedProviderMark({ provider }: { provider: ListedProvider }) {
  const icon = provider.id === OWN_ENDPOINT.id ? 'hard-drive' : brandIcon(provider.id);
  return (
    <IconTile aria-hidden>
      {icon ? (
        <Icon name={icon} size="sm" />
      ) : (
        <Text as="span" size="micro" weight="heavy" color="muted">
          {providerInitials(provider.name)}
        </Text>
      )}
    </IconTile>
  );
}

interface EvoProviderListProps {
  onChoose: (provider: ListedProvider) => void;
  /** Starts in the search field: the person came back to the list and what they pressed is gone. */
  autoFocus: boolean;
}

/** The providers to connect, searched by name or host. */
export function EvoProviderList({ onChoose, autoFocus }: EvoProviderListProps) {
  const [providers, setProviders] = useState<ListedProvider[] | null>(null);
  const [failed, setFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    let current = true;
    loadListedProviders().then(
      (list) => current && setProviders(list),
      () => current && setFailed(true),
    );
    return () => {
      current = false;
    };
  }, [attempt]);

  if (failed) {
    return (
      <Stack gap="snug" align="start">
        <Alert variant="error">The list of providers could not be loaded.</Alert>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => {
            setFailed(false);
            setAttempt((n) => n + 1);
          }}
        >
          Try again
        </Button>
      </Stack>
    );
  }
  if (!providers) {
    return (
      <Text size="supporting" color="muted" role="status">
        Loading the providers…
      </Text>
    );
  }

  return (
    <Combobox label="Search providers">
      <ComboboxInput placeholder={`Search ${providers.length} providers…`} autoFocus={autoFocus} />
      <ComboboxList label="Providers">
        <ComboboxEmpty>No provider in the list matches. Connect it by its address:</ComboboxEmpty>
        {LISTED_GROUPS.map(({ group, heading }) => (
          <ComboboxGroup key={group} heading={heading} forceMount={group === OWN_ENDPOINT.group}>
            {providers
              .filter((p) => p.group === group)
              .map((p) => (
                <ComboboxItem
                  key={p.id}
                  value={p.id}
                  keywords={[p.name, listedHost(p)]}
                  // Always there: it connects what the list lacks.
                  forceMount={p.id === OWN_ENDPOINT.id}
                  onSelect={() => onChoose(p)}
                >
                  <ListedProviderMark provider={p} />
                  <Stack gap="none" minWidth="none">
                    <Text as="span" size="supporting" weight="emphasis" truncate>
                      {p.name}
                    </Text>
                    <Text as="span" size="caption" color="muted" truncate>
                      {listedHost(p)}
                    </Text>
                  </Stack>
                </ComboboxItem>
              ))}
          </ComboboxGroup>
        ))}
      </ComboboxList>
    </Combobox>
  );
}

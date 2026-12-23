'use client';

/** @tier 3 — catalogs/plugins-scoped. The plugin page's primary action. */

import { useState } from 'react';
import {
  Button,
  Combobox,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
  Icon,
  Popover,
  PopoverContent,
  PopoverTrigger,
  Separator,
  Stack,
  Text,
} from '@keelgate/hades';
import { isDeclared, type BundleRow } from '../../../../_types';

interface Props {
  /** The bundles that do not hold the plugin, declared ones included to show why they cannot take it. */
  candidates: BundleRow[];
  onAdd: (bundle: BundleRow) => void;
  onNew: () => void;
  disabled?: boolean;
}

export function AddPluginToBundle({ candidates, onAdd, onNew, disabled }: Props) {
  const [open, setOpen] = useState(false);
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button size="sm" disabled={disabled}>
          <Icon name="plus" size="xs" label="" />
          Add to bundle
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" aria-label="Add to bundle">
        <Combobox label="Search bundles">
          <ComboboxInput placeholder="Search bundles" />
          <ComboboxList label="Bundles">
            {candidates.map((bundle) => (
              <ComboboxItem
                key={bundle.slug}
                value={bundle.slug}
                keywords={[bundle.name]}
                disabled={isDeclared(bundle)}
                onSelect={() => {
                  setOpen(false);
                  onAdd(bundle);
                }}
              >
                <Stack direction="horizontal" align="center" gap="snug" grow minWidth="none">
                  <Stack grow minWidth="none">
                    <Text as="span" size="supporting" truncate>
                      {bundle.name}
                    </Text>
                  </Stack>
                  {isDeclared(bundle) && (
                    <Text as="span" size="micro" color="subtle">
                      Managed in git
                    </Text>
                  )}
                </Stack>
              </ComboboxItem>
            ))}
            {candidates.length === 0 && (
              <Stack padding="snug">
                <Text size="caption" color="subtle">
                  The plugin is in every bundle.
                </Text>
              </Stack>
            )}
            <Separator />
            {/* Always listed, whatever the search. */}
            <ComboboxItem
              value="new bundle"
              forceMount
              onSelect={() => {
                setOpen(false);
                onNew();
              }}
            >
              <Icon name="plus" size="xs" color="muted" label="" />
              <Text as="span" size="supporting">
                New bundle…
              </Text>
            </ComboboxItem>
          </ComboboxList>
        </Combobox>
      </PopoverContent>
    </Popover>
  );
}

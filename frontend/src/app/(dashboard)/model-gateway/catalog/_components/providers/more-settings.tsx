'use client';

/** @tier 3 — model-gateway-scoped. Promote to src/components/ if a second feature needs this. */
import { useState, type ReactNode } from 'react';
import {
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Icon,
  Stack,
} from '@keelgate/hades';

interface MoreSettingsProps {
  /** Something inside needs attention, so it shows whatever the person chose. */
  forceOpen?: boolean;
  children: ReactNode;
}

/** The settings few people change, closed until asked for. */
export function MoreSettings({ forceOpen = false, children }: MoreSettingsProps) {
  const [chosen, setChosen] = useState(false);
  const open = chosen || forceOpen;
  return (
    <Collapsible open={open} onOpenChange={setChosen}>
      <Stack direction="horizontal">
        <CollapsibleTrigger asChild>
          <Button type="button" variant="ghost" size="sm">
            More settings
            <Icon name={open ? 'chevron-up' : 'chevron-down'} size="2xs" />
          </Button>
        </CollapsibleTrigger>
      </Stack>
      <CollapsibleContent>
        <Stack gap="comfortable" paddingTop="cozy">
          {children}
        </Stack>
      </CollapsibleContent>
    </Collapsible>
  );
}

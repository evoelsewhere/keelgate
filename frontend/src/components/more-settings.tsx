'use client';

/** @tier 2 — keelgate-domain-aware: the console item forms. Used by: connections, mcp-gateway. */

import { useState, type ReactNode } from 'react';
import {
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Icon,
  Stack,
} from '@keelgate/hades';

/** The settings most forms can leave alone, folded away. */
export function MoreSettings({
  children,
  open: startOpen = false,
}: {
  children: ReactNode;
  open?: boolean;
}) {
  const [open, setOpen] = useState(startOpen);
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <Stack gap="comfortable" minWidth="none">
        <Stack direction="horizontal">
          <CollapsibleTrigger asChild>
            <Button type="button" variant="ghost" size="sm">
              <Icon name={open ? 'chevron-down' : 'chevron-right'} size="2xs" />
              More settings
            </Button>
          </CollapsibleTrigger>
        </Stack>
        <CollapsibleContent>
          <Stack gap="comfortable" minWidth="none">
            {children}
          </Stack>
        </CollapsibleContent>
      </Stack>
    </Collapsible>
  );
}

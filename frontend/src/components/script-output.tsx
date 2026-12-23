'use client';

/**
 * @tier 2 — keelgate-domain-aware: the end of what a setup script wrote, shown when asked for.
 * Used by: environments, the run page.
 */

import { useState } from 'react';
import {
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Icon,
  Stack,
  Text,
} from '@keelgate/hades';

export function ScriptOutput({ text }: { text: string }) {
  const [open, setOpen] = useState(false);
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <Stack gap="tight">
        <Stack direction="horizontal">
          <CollapsibleTrigger asChild>
            <Button variant="ghost" size="xs">
              <Icon name={open ? 'chevron-down' : 'chevron-right'} size="2xs" label="" />
              {open ? 'Hide output' : 'Show the end of its output'}
            </Button>
          </CollapsibleTrigger>
        </Stack>
        <CollapsibleContent>
          <Stack
            role="region"
            aria-label="Script output"
            tabIndex={0}
            overflowY="auto"
            padding="cozy"
            style={{
              maxHeight: '14rem',
              borderRadius: 'var(--radius-md)',
              background: 'var(--color-surface-elevated)',
            }}
          >
            <Text
              size="micro"
              mono
              color="muted"
              style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}
            >
              {text}
            </Text>
          </Stack>
        </CollapsibleContent>
      </Stack>
    </Collapsible>
  );
}

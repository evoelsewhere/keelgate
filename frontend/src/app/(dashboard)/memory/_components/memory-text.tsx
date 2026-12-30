'use client';

/**
 * @tier 3 · memory-scoped. The content of a memory: its text, why, and its sources. Runs write them
 * too, so all of it is plain text with its unseen characters written out, and only an http(s)
 * source becomes a link, under its whole address. Used by the memory lists and the run page.
 */

import { Anchor, Callout, List, ListItem, Stack, Text } from '@keelgate/hades';
import { isSafeUrl } from '@keelgate/lib/safe-url';
import type { MemoryBody } from '@keelgate/shared/api';
import { visible } from '../../catalogs/_utils/visible';

const WRAP = { overflowWrap: 'anywhere' } as const;

export function MemoryText({ memory }: { memory: MemoryBody }) {
  return (
    <Stack gap="snug" minWidth="none" maxWidth="document">
      <Text size="supporting" weight="emphasis" preserveWhitespace style={WRAP}>
        {visible(memory.text)}
      </Text>
      {memory.reason && (
        <Text size="supporting" color="muted" preserveWhitespace style={WRAP}>
          Why: {visible(memory.reason)}
        </Text>
      )}
      {memory.sources.length > 0 && (
        <Stack gap="tight" minWidth="none">
          <Text size="caption" color="muted">
            {memory.sources.length === 1 ? 'Source' : 'Sources'}
          </Text>
          <List gap="tight">
            {memory.sources.map((source) => (
              <ListItem key={source}>
                <Text size="caption" style={{ ...WRAP, lineHeight: 1.5 }}>
                  {isSafeUrl(source) ? (
                    <Anchor href={source} target="_blank" rel="noopener noreferrer nofollow">
                      {visible(source)}
                    </Anchor>
                  ) : (
                    visible(source)
                  )}
                </Text>
              </ListItem>
            ))}
          </List>
        </Stack>
      )}
    </Stack>
  );
}

/** Stands with a proposal that holds words of a run that somebody caused whom the platform does not know. */
export function OutsideWarning({ suggested }: { suggested: boolean }) {
  return (
    <Callout variant="warning">
      <Stack gap="tight">
        <Text size="supporting" weight="emphasis">
          {suggested
            ? 'Part of this comes from a run that somebody outside started or joined'
            : 'Somebody outside started or joined this run'}
        </Text>
        <Text size="caption" color="muted">
          They may have put these words there. Check the sources yourself before you accept it.
        </Text>
      </Stack>
    </Callout>
  );
}

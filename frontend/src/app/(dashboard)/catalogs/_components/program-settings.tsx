/** @tier 3 — catalogs-scoped. The folder and the environment a program starts with, one to a line. */

import { Stack, Text } from '@keelgate/hades';

export function ProgramSettings({ lines }: { lines: string[] }) {
  if (lines.length === 0) return null;
  return (
    <Stack gap="none" minWidth="none" role="group" aria-label="Folder and environment">
      {lines.map((line) => (
        <Text
          key={line}
          size="caption"
          mono
          color="muted"
          preserveWhitespace
          style={{ overflowWrap: 'anywhere' }}
        >
          {line}
        </Text>
      ))}
    </Stack>
  );
}

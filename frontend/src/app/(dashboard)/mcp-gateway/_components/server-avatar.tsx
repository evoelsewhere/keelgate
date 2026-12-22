/** @tier 3 — mcp-gateway-scoped. The square tile showing the initial of an MCP server's display name. */
'use client';

import { IconTile, Text } from '@keelgate/hades';

const TILE = { xs: 'sm', sm: 'md', md: 'md', lg: 'lg' } as const;

interface ServerAvatarProps {
  /** The server's display name; its first letter is the tile's glyph. */
  name: string;
  /** The first-party keelgate server gets the accent tile; everything else neutral. */
  accent?: boolean;
  size?: keyof typeof TILE;
}

export function ServerAvatar({ name, accent = false, size = 'md' }: ServerAvatarProps) {
  return (
    <IconTile tone={accent ? 'accent' : 'muted'} size={TILE[size]} aria-hidden>
      <Text as="span" size={size === 'xs' ? 'micro' : 'caption'} weight="strong">
        {(name[0] ?? '?').toUpperCase()}
      </Text>
    </IconTile>
  );
}

'use client';

/**
 * @tier 2 — App-level shared icon behaviour (no keelgate domain knowledge). Used by: agents, skills.
 *
 * The icon of a row's quiet action, such as Remove. With a pointer it shows while the row is hovered
 * or focused; a touch screen has no hover, so there it always shows instead of being an invisible
 * target.
 */
import { Icon, type IconName } from '@keelgate/hades';
import { useMediaQuery } from './use-media-query';

export interface RowActionIconProps {
  name: IconName;
  size?: '2xs' | 'xs';
}

export function RowActionIcon({ name, size = '2xs' }: RowActionIconProps) {
  const hovers = useMediaQuery('(hover: hover)');
  return <Icon name={name} size={size} color="muted" groupReveal={hovers} />;
}

/** @tier 2 — keelgate-domain-aware: names a skill Marketplace. Used by: skills, run page. */
import { Badge } from '@keelgate/hades';

interface MarketplaceBadgeProps {
  /** The Marketplace's `owner/repo` where the page knows it, or its slug. */
  name: string;
}

/** The Marketplace a skill comes from, as the pill the skill catalog uses for tags. */
export function MarketplaceBadge({ name }: MarketplaceBadgeProps) {
  return (
    <Badge variant="secondary" size="sm">
      {name}
    </Badge>
  );
}

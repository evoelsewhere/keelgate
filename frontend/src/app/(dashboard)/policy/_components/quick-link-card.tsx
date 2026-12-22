/**
 * @tier 3 — policy scoped. Navigation card with icon, title, and description.
 * @promote-to-tier-2 if: another feature overview section needs nav/shortcut cards.
 */
import Link from 'next/link';
import { Card, CardContent, CardHeader, CardTitle, Text } from '@keelgate/hades';

export interface QuickLinkCardProps {
  icon: React.ReactNode;
  title: string;
  description: string;
  href: string;
}

/** The whole card is the link; `interactive` gives it the hover and focus treatment. */
export function QuickLinkCard({ icon, title, description, href }: QuickLinkCardProps) {
  return (
    <Link href={href}>
      <Card column interactive>
        <CardHeader compact icon={icon}>
          <CardTitle>{title}</CardTitle>
        </CardHeader>
        <CardContent>
          <Text size="caption" color="muted">
            {description}
          </Text>
        </CardContent>
      </Card>
    </Link>
  );
}

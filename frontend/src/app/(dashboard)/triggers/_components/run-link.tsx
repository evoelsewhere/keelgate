import Link from 'next/link';
import { Anchor } from '@keelgate/hades';

/**
 * @tier 3: triggers-scoped. The run that a delivery started, in a row that opens the delivery. It takes the tap 4 px above
 * and below its text, without a higher line, and a tap on it goes to the run and not into the delivery.
 */
export function RunLink({ href, children }: { href: string; children: string }) {
  return (
    <Anchor asChild>
      <Link
        href={href}
        onClick={(e) => e.stopPropagation()}
        style={{
          display: 'inline-block',
          paddingBlock: 4,
          marginBlock: -4,
          verticalAlign: 'top',
        }}
      >
        {children}
      </Link>
    </Anchor>
  );
}

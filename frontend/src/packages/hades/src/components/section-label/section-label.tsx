import * as React from 'react';
import { cva, type VariantProps } from 'class-variance-authority';
import { cn } from '../../utils';

/** @tier 1 — Zero keelgate domain knowledge. The label of a region of dense UI. */

/**
 * The one label treatment in Hades. Exported so a surface that cannot render a
 * `<SectionLabel>` element, such as a stat card's label span, still draws the same label.
 *
 * - `default`: 13px, medium, muted, in the case the text is written in.
 * - `overline`: 10px capitals, tracked and subtle. For the account menu, which belongs to the
 *   sidebar; pages use `default`.
 */
const sectionLabelVariants = cva('font-sans', {
  variants: {
    variant: {
      default: 'text-[13px] font-medium text-muted',
      overline: 'text-[10px] font-semibold uppercase tracking-[0.13em] text-subtle',
    },
  },
  defaultVariants: { variant: 'default' },
});

export type SectionLabelProps = React.HTMLAttributes<HTMLDivElement> &
  VariantProps<typeof sectionLabelVariants>;

/**
 * SectionLabel
 *
 * A short heading that separates blocks inside a dense panel. It organises without competing with
 * the content it introduces. Write the text in sentence case.
 *
 * Use `Heading` for headings that carry meaning on their own; this is for labelling regions of a
 * form or detail panel.
 *
 * ```tsx
 * <SectionLabel>Endpoint</SectionLabel>
 * ```
 */
const SectionLabel = React.forwardRef<HTMLDivElement, SectionLabelProps>(
  ({ className, variant, children, ...props }, ref) => (
    <div
      ref={ref}
      data-slot="section-label"
      className={cn(sectionLabelVariants({ variant }), className)}
      {...props}
    >
      {children}
    </div>
  ),
);
SectionLabel.displayName = 'SectionLabel';

export { SectionLabel, sectionLabelVariants };

import * as React from 'react';
import { Stack } from '../layout/stack';
import { Heading, Text } from '../typography/typography';

export interface SectionHeadingProps {
  /** Section title — drawn as a `Heading variant="subsection"`, an `<h2>`. */
  title: string;
  /** Optional purpose statement under the title — supporting, muted. */
  description?: string;
  /** Section body content, rendered below the heading. */
  children?: React.ReactNode;
}

/**
 * SectionHeading
 *
 * The heading of a wizard step or a configuration section: a subsection title and an optional
 * purpose statement.
 *
 * ```tsx
 * <SectionHeading
 *   title="Identity"
 *   description="Name your agent and describe what it does."
 * />
 * ```
 */
const SectionHeading = React.forwardRef<HTMLDivElement, SectionHeadingProps>(
  ({ title, description, children }, ref) => (
    <Stack ref={ref} data-slot="section-heading" gap="tight">
      <Heading variant="subsection" level={2}>
        {title}
      </Heading>
      {description ? (
        <Text size="supporting" color="muted">
          {description}
        </Text>
      ) : null}
      {children ? (
        <Stack gap="relaxed" paddingTop="snug">
          {children}
        </Stack>
      ) : null}
    </Stack>
  ),
);

SectionHeading.displayName = 'SectionHeading';

export { SectionHeading };

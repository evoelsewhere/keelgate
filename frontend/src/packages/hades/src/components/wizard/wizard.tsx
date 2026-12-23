'use client';

/** @tier 1 — Zero keelgate domain knowledge. Multi-step builder modal chrome: rail, step, review card, footer. */

import * as React from 'react';
import { Alert } from '../alert/alert';
import { Button } from '../button/button';
import { Card, CardContent, CardHeader } from '../card/card';
import { Collapsible, CollapsibleContent } from '../collapsible/collapsible';
import { Icon } from '../icon/icon';
import { Stack } from '../layout/stack';
import { Modal, ModalAccessibleTitle } from '../modal/modal';
import { Popover, PopoverContent, PopoverTrigger } from '../popover/popover';
import { Progress } from '../progress/progress';
import { Separator } from '../separator/separator';
import { StepConnector } from '../step-dot/step-connector';
import { Show } from '../show/show';
import { StepDot } from '../step-dot/step-dot';
import { Heading, Text } from '../typography/typography';
import type { IconName } from '../icon/icon';

// ── Interfaces ────────────────────────────────────────────────────────────────

export interface WizardRailStep {
  id: string;
  title: string;
  sub: string;
}

export interface WizardRailProps {
  /**
   * Accessible name of the rail (e.g. "Create agent", "New trigger"). The rail draws no title:
   * the header says the same.
   */
  label: string;
  steps: WizardRailStep[];
  current: number;
  /** Highest step index reached; steps beyond it are disabled. */
  maxVisited: number;
  onGoTo: (index: number) => void;
  /** Info card rendered at the bottom of the rail. Copy differs between wizards. */
  footer?: React.ReactNode;
}

interface WizardHeaderProps {
  icon: IconName;
  title: string;
  subtitle?: string | undefined;
  actions?: React.ReactNode;
  onClose: () => void;
}

export interface WizardFooterProps {
  step: number;
  totalSteps: number;
  /** Omit to hide the Back button (agent builder hides it at step 0). */
  onBack?: () => void;
  /** @default "Back" */
  backLabel?: string;
  onNext: () => void;
  nextDisabled?: boolean;
  /** Swaps Continue → Submit on the final step. */
  onSubmit?: () => void;
  /** @default "Create" */
  submitLabel?: string;
  /** Disables both buttons and shows pendingLabel on the primary action. */
  pending?: boolean;
  /** @default "Creating…" */
  pendingLabel?: string;
}

export interface WizardReviewCardProps {
  icon: IconName;
  title: string;
  rows: { label: string; value: string; mono?: boolean }[];
  /** Renders an Edit button in the card header when provided. */
  onEdit?: () => void;
  /** Block-level content below the rows (e.g. a multi-line prompt block). */
  children?: React.ReactNode;
}

export interface WizardStepProps {
  children: React.ReactNode;
  /**
   * When true, the step fills the full modal body with no rail or footer.
   * Use for a pre-flow phase such as a kind picker; use `Wizard.Success` for the post-flow screen.
   * Progress bar displays a frozen value while any fullPage step is active.
   * Like `Wizard.Success`, it is only recognised as a direct child of `<Wizard>`: wrapping it in a
   * fragment or a helper component leaves the rail and footer on screen.
   */
  fullPage?: boolean;
}

export interface WizardSuccessProps {
  title: string;
  description?: React.ReactNode;
  /** @default 'check-circle' */
  icon?: IconName;
  /** Extra body between the description and the actions (e.g. a one-time secret). */
  children?: React.ReactNode;
  /** Order and emphasis are the caller's. */
  actions: React.ReactNode;
}

export interface WizardProps {
  open: boolean;
  onClose: () => void;
  icon: IconName;
  title: string;
  /** Subtitle chip — the draft id or kind name. Omit when there is nothing meaningful to show. */
  subtitle?: string;
  /** Feature-specific controls between the subtitle and the close button (e.g. save-status indicator). */
  actions?: React.ReactNode;
  /** Must be a <Wizard.Rail> element. Omit when the active step is fullPage. */
  rail?: React.ReactElement<WizardRailProps>;
  /** Pass <Wizard.Footer> with the caller's step handlers. Omit when the active step is fullPage. */
  footer?: React.ReactElement<WizardFooterProps>;
  /**
   * Validation hint text. An `'error'` (the default: the step is invalid) is drawn in the footer,
   * beside the button it holds back (above the buttons on a narrow screen), and describes that
   * button. A `'warning'` (the step is valid, with a caveat) is a banner above the step content
   * that rolls down when set and up when it clears, as is an error where there is no footer.
   */
  hint?: string;
  /** @default 'error' */
  hintVariant?: 'error' | 'warning';
  children: React.ReactNode;
}

// ── Sub-components ────────────────────────────────────────────────────────────

/** The error the root hands to its footer, and the id the footer's button is described by. */
const FooterHintContext = React.createContext<{ hint: string; id: string } | null>(null);

const WizardHeader = React.forwardRef<HTMLDivElement, WizardHeaderProps>(
  ({ icon, title, subtitle, actions, onClose }, ref) => (
    <Stack
      ref={ref}
      data-slot="wizard-header"
      direction="horizontal"
      align="center"
      gap="cozy"
      height="header"
      shrink={false}
      className="pl-4"
    >
      <Icon name={icon} size="sm" container containerVariant="accent" label="" />
      <Text as="span" size="supporting" weight="heavy">
        {title}
      </Text>
      <Stack grow />
      {subtitle && (
        <Text as="span" size="micro" mono color="subtle">
          {subtitle}
        </Text>
      )}
      {/* The gap keeps the close button's focus ring off the text beside it. */}
      <Stack direction="horizontal" align="stretch" gap="snug" className="h-full">
        {actions}
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={`Close ${title}`}
          onClick={onClose}
          className="h-full w-auto aspect-square rounded-none lg:rounded-tr-xl"
        >
          <Icon name="close" />
        </Button>
      </Stack>
    </Stack>
  ),
);
WizardHeader.displayName = 'WizardHeader';

const WizardRail = React.forwardRef<HTMLDivElement, WizardRailProps>(
  ({ label, steps, current, maxVisited, onGoTo, footer }, ref) => (
    <Stack
      ref={ref}
      data-slot="wizard-rail"
      role="group"
      aria-label={label}
      minWidth="compact"
      maxWidth="compact"
      shrink={false}
      paddingBlock="relaxed"
      paddingInline="comfortable"
      overflowY="auto"
    >
      <Stack>
        {steps.map((s, i) => {
          const done = i < current;
          const isCurrent = i === current;
          return (
            <Button
              key={s.id}
              variant="ghost"
              size="tile"
              fullWidth
              disabled={i > maxVisited}
              onClick={() => onGoTo(i)}
              aria-current={isCurrent ? 'step' : undefined}
            >
              <Stack direction="horizontal" gap="cozy" paddingInline="snug">
                <Stack align="center" gap="none" shrink={false}>
                  <StepDot size="lg" state={done ? 'complete' : isCurrent ? 'current' : 'pending'}>
                    {done ? <Icon name="check" size="xs" /> : i + 1}
                  </StepDot>
                  {i < steps.length - 1 && <StepConnector complete={done} />}
                </Stack>
                <Stack gap="tight" paddingBottom="relaxed" paddingTop="tight" textAlign="start">
                  <Text
                    as="span"
                    size="supporting"
                    weight="heavy"
                    color={isCurrent || done ? 'foreground' : 'subtle'}
                  >
                    {s.title}
                  </Text>
                  <Text as="span" size="micro" color="subtle">
                    {s.sub}
                  </Text>
                </Stack>
              </Stack>
            </Button>
          );
        })}
      </Stack>

      <Stack grow />

      {footer}
    </Stack>
  ),
);
WizardRail.displayName = 'WizardRail';

/**
 * The rail on a narrow screen: one line, "Step 2 of 4: Sandbox", that opens a list of the steps
 * already visited. Rendered by WizardRoot below the lg breakpoint, for a wizard of two steps or
 * more.
 *
 * The list is a Popover, not a DropdownMenu: the Popover shares the Modal's dismissable layer, so
 * Escape closes the list and leaves the wizard open.
 */
const WizardStepLine = ({ steps, current, maxVisited, onGoTo }: WizardRailProps) => {
  const textId = React.useId();
  const [open, setOpen] = React.useState(false);
  return (
    <Stack data-slot="wizard-step-line" paddingInline="snug" paddingBottom="tight" shrink={false}>
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
          <Button variant="ghost" size="sm" fullWidth aria-label="Steps" aria-describedby={textId}>
            <Stack
              id={textId}
              direction="horizontal"
              align="center"
              gap="tight"
              grow
              minWidth="none"
            >
              <Text as="span" size="supporting" color="muted" className="shrink-0">
                Step {current + 1} of {steps.length}:{' '}
              </Text>
              <Text as="span" size="supporting" weight="emphasis" truncate>
                {steps[current]?.title}
              </Text>
            </Stack>
            <Icon name="chevron-down" size="xs" color="subtle" label="" />
          </Button>
        </PopoverTrigger>
        {/* Never wider than the screen less its margins; a long step name is cut with an ellipsis. */}
        <PopoverContent
          align="start"
          aria-label="Visited steps"
          collisionPadding={16}
          className="max-w-[calc(100vw-2rem)]"
        >
          <Stack gap="none" minWidth="none">
            {steps.slice(0, maxVisited + 1).map((s, i) => (
              <Button
                key={s.id}
                variant="ghost"
                size="sm"
                fullWidth
                aria-current={i === current ? 'step' : undefined}
                onClick={() => {
                  setOpen(false);
                  onGoTo(i);
                }}
              >
                <Stack grow textAlign="start" minWidth="none">
                  <Text
                    as="span"
                    size="supporting"
                    weight={i === current ? 'emphasis' : 'regular'}
                    truncate
                    title={s.title}
                  >
                    {`${i + 1}. ${s.title}`}
                  </Text>
                </Stack>
              </Button>
            ))}
          </Stack>
        </PopoverContent>
      </Popover>
    </Stack>
  );
};

/**
 * Scrollable content region for a single step. Wraps children in the
 * overflowY="auto" scroll layer and the document-width constraint.
 * Render one per active step based on caller step state.
 *
 * Pass `fullPage` to fill the entire modal body with no rail or footer —
 * use for a pre-flow phase such as a kind picker. For the post-flow screen use `Wizard.Success`.
 */
const WizardStep = React.forwardRef<HTMLDivElement, WizardStepProps>(
  ({ children, fullPage }, ref) => {
    if (fullPage) {
      return (
        <Stack ref={ref} data-slot="wizard-step-full" grow overflow="hidden">
          {children}
        </Stack>
      );
    }
    return (
      <Stack ref={ref} data-slot="wizard-step" grow overflowY="auto" align="center">
        <Stack
          minWidth={{ lg: 'document' }}
          maxWidth={{ lg: 'document' }}
          padding="loose"
          gap="relaxed"
          className="w-full lg:w-auto !px-4 lg:!px-8"
        >
          {children}
        </Stack>
      </Stack>
    );
  },
);
WizardStep.displayName = 'WizardStep';

/**
 * Post-flow screen: a centred icon, title, description, optional body and actions. It fills the
 * modal body like `Wizard.Step fullPage`, so the rail and footer are hidden while it is a direct
 * child of `<Wizard>` (wrapping it in a fragment or helper component stops it being recognised).
 *
 * Accessibility: the submit button that had focus unmounts with the form, so on mount focus moves
 * to the title (Tab then reaches the actions in order, and a one-time secret in `children` is read
 * before the actions). Focus moves on mount only, so it moves again each time the screen remounts.
 */
const WizardSuccess = React.forwardRef<HTMLDivElement, WizardSuccessProps>(
  ({ title, description, icon = 'check-circle', children, actions }, ref) => {
    const titleRef = React.useRef<HTMLElement>(null);
    React.useEffect(() => {
      titleRef.current?.focus();
    }, []);
    return (
      <Stack ref={ref} data-slot="wizard-step-full" grow overflow="hidden">
        <Stack
          data-slot="wizard-success"
          grow
          align="center"
          justify="center"
          gap="comfortable"
          padding="loose"
          overflowY="auto"
        >
          <Stack align="center" gap="snug">
            <Icon
              name={icon}
              size="xl"
              color="accent"
              container
              containerVariant="accent"
              circle
              label=""
            />
            <Heading ref={titleRef} variant="subsection" tabIndex={-1} className="outline-none">
              {title}
            </Heading>
            {description && (
              <Text size="supporting" color="muted" align="center">
                {description}
              </Text>
            )}
          </Stack>
          {children}
          <Stack direction="horizontal" gap="cozy" wrap justify="center">
            {actions}
          </Stack>
        </Stack>
      </Stack>
    );
  },
);
WizardSuccess.displayName = 'WizardSuccess';

/** Gap container for a stack of Wizard.ReviewCard children. Used inside Wizard.Step on review screens. */
const WizardReviewStep = React.forwardRef<HTMLDivElement, { children: React.ReactNode }>(
  ({ children }, ref) => (
    <Stack ref={ref} data-slot="wizard-review-step" gap="cozy">
      {children}
    </Stack>
  ),
);
WizardReviewStep.displayName = 'WizardReviewStep';

const WizardReviewCard = React.forwardRef<HTMLDivElement, WizardReviewCardProps>(
  ({ icon, title, rows, onEdit, children }, ref) => (
    <Card ref={ref} data-slot="wizard-review-card">
      <CardHeader
        compact
        divider
        leadingIcon={icon}
        title={title}
        action={
          onEdit && (
            <Button variant="ghost" size="xs" onClick={onEdit}>
              Edit
            </Button>
          )
        }
      />
      {/* The sides of the header above, so the rows line up under its title. */}
      <CardContent padded compact className="px-6">
        <Stack gap="none">
          {rows.map((row, i) => (
            <Stack key={row.label} gap="none">
              {i > 0 && <Separator />}
              <Stack direction="horizontal" align="start" gap="comfortable" paddingBlock="snug">
                <Stack shrink={false}>
                  <Text size="caption" color="subtle">
                    {row.label}
                  </Text>
                </Stack>
                {/* A long value wraps beside its label, broken where it has no spaces. */}
                <Stack grow minWidth="none" style={{ overflowWrap: 'anywhere' }}>
                  <Text size="caption" mono={row.mono ?? false} align="end">
                    {row.value}
                  </Text>
                </Stack>
              </Stack>
            </Stack>
          ))}
          {children && (
            <>
              <Separator />
              {children}
            </>
          )}
        </Stack>
      </CardContent>
    </Card>
  ),
);
WizardReviewCard.displayName = 'WizardReviewCard';

const WizardFooter = React.forwardRef<HTMLDivElement, WizardFooterProps>(
  (
    {
      step,
      totalSteps,
      onBack,
      backLabel = 'Back',
      onNext,
      nextDisabled,
      onSubmit,
      submitLabel = 'Create',
      pending,
      pendingLabel = 'Creating…',
    },
    ref,
  ) => {
    const error = React.useContext(FooterHintContext);
    const describedBy = error?.id;
    return (
      <Stack
        ref={ref}
        data-slot="wizard-footer"
        direction="horizontal"
        align="center"
        padding="comfortable"
        paddingInline="relaxed"
        shrink={false}
        className="lg:py-[--spacing-comfortable] py-[--spacing-relaxed] gap-3 lg:gap-[--spacing-comfortable] !px-4 lg:!px-6 flex-wrap lg:flex-nowrap"
      >
        {/* Mobile: one-third back cell — omitted entirely when there is no back action */}
        {onBack && (
          <Stack grow className="basis-0 lg:hidden">
            <Button
              variant="secondary"
              size="lg"
              responsiveSize="xl"
              onClick={onBack}
              disabled={pending}
            >
              <Icon name="chevron-left" />
              {backLabel}
            </Button>
          </Stack>
        )}

        {/* Desktop: back button */}
        <Show above="lg">
          {onBack && (
            <Button variant="secondary" onClick={onBack} disabled={pending}>
              <Icon name="chevron-left" />
              {backLabel}
            </Button>
          )}
        </Show>

        {/* Why the button is held back: its own line above the buttons on a phone, left of the
          right-side group on desktop. Without one, a spacer pushes that group to the right. */}
        {error ? (
          <Stack
            id={error.id}
            data-slot="wizard-footer-hint"
            role="alert"
            direction="horizontal"
            align="center"
            gap="snug"
            minWidth="none"
            className="order-first basis-full lg:order-none lg:basis-0 lg:grow lg:justify-end"
          >
            <Icon name="alert-circle" size="xs" color="status-error" label="" />
            <Text as="span" size="supporting" color="muted">
              {error.hint}
            </Text>
          </Stack>
        ) : (
          <Stack grow className="hidden lg:flex" />
        )}

        {/* Mobile: two-thirds continue cell (full-width when no back); Desktop: step count + continue grouped right */}
        <Stack
          direction="horizontal"
          align="center"
          gap="comfortable"
          className={`basis-0 lg:[flex-grow:0] lg:basis-auto${onBack ? ' [flex-grow:2]' : ' [flex-grow:1]'}`}
        >
          <Text
            as="span"
            size="caption"
            color="subtle"
            align="center"
            className="hidden lg:block whitespace-nowrap"
          >
            Step {step + 1} of {totalSteps}
          </Text>
          <Stack className="flex-1 lg:flex-none">
            {onSubmit ? (
              <Button
                fullWidth
                size="md"
                responsiveSize="xl"
                onClick={onSubmit}
                disabled={pending || nextDisabled}
                aria-describedby={describedBy}
              >
                {pending ? pendingLabel : submitLabel}
                <Icon name="rocket" />
              </Button>
            ) : (
              <Button
                fullWidth
                size="md"
                responsiveSize="xl"
                onClick={onNext}
                disabled={pending || nextDisabled}
                aria-describedby={describedBy}
              >
                {pending ? pendingLabel : 'Continue'}
                <Icon name="arrow-right" />
              </Button>
            )}
          </Stack>
        </Stack>
      </Stack>
    );
  },
);
WizardFooter.displayName = 'WizardFooter';

// ── Root ──────────────────────────────────────────────────────────────────────

interface WizardHintProps {
  hint: string | undefined;
  variant: 'error' | 'warning';
}

/**
 * Validation banner that rolls down when `hint` is set and up when it clears, using the shared
 * Collapsible height animation. The last hint is kept while the exit runs, since `hint` is already
 * undefined by then and the banner would otherwise roll up empty.
 */
function WizardHint({ hint, variant }: WizardHintProps) {
  const [last, setLast] = React.useState<{ hint: string; variant: 'error' | 'warning' }>();
  if (hint && (last?.hint !== hint || last.variant !== variant)) {
    setLast({ hint, variant });
  }
  const shown = hint ? { hint, variant } : last;

  return (
    <Collapsible open={Boolean(hint)} data-slot="wizard-hint">
      <CollapsibleContent aria-hidden={hint ? undefined : true}>
        {shown && (
          <Alert variant={shown.variant} className="rounded-none border-x-0 border-t-0">
            <Icon
              name={shown.variant === 'warning' ? 'triangle-alert' : 'alert-circle'}
              size="xs"
              label=""
            />
            <Text size="caption" color="muted">
              {shown.hint}
            </Text>
          </Alert>
        )}
      </CollapsibleContent>
    </Collapsible>
  );
}

/**
 * Full builder modal: owns the Modal shell, renders the header and progress bar,
 * and lays out the rail + scrollable content column + footer.
 *
 * Pass `open`, `onClose`, `icon`, and `title` as props. Children should be
 * one or more Wizard.Step (or Wizard.ReviewStep) elements, or a Wizard.Success. When a
 * Wizard.Step with `fullPage` or a Wizard.Success is a direct child, the rail and footer
 * are hidden and the progress bar freezes at its last non-fullPage value.
 */
const WizardRoot = React.forwardRef<HTMLDivElement, WizardProps>(
  (
    {
      open,
      onClose,
      icon,
      title,
      subtitle,
      actions,
      rail,
      footer,
      hint,
      hintVariant = 'error',
      children,
    },
    ref,
  ) => {
    const [frozenProgress, setFrozenProgress] = React.useState(0);
    const hintId = React.useId();
    // An error belongs beside the button it holds back; a warning, or an error with no footer to
    // hold it, stays above the step.
    const footerHint = hint && hintVariant === 'error' && footer ? { hint, id: hintId } : null;

    const childArray = React.Children.toArray(children);
    const activeIsFullPage = childArray.some(
      (child) =>
        React.isValidElement(child) &&
        (child.type === WizardSuccess ||
          (child.type === WizardStep &&
            (child as React.ReactElement<WizardStepProps>).props.fullPage === true)),
    );

    const footerEl = footer ? (footer as React.ReactElement<WizardFooterProps>) : null;
    const progressValue = footerEl
      ? ((footerEl.props.step + 1) / Math.max(1, footerEl.props.totalSteps)) * 100
      : 0;

    React.useEffect(() => {
      if (!activeIsFullPage) {
        setFrozenProgress(progressValue);
      }
    }, [activeIsFullPage, progressValue]);

    const displayProgress = activeIsFullPage ? frozenProgress : progressValue;
    const railProps = rail ? (rail as React.ReactElement<WizardRailProps>).props : undefined;

    return (
      <Modal open={open} onClose={onClose} size="builder" dismissOnOutsideClick={false}>
        <ModalAccessibleTitle>{title}</ModalAccessibleTitle>
        <Stack ref={ref} data-slot="wizard" grow overflow="hidden" gap="none">
          <WizardHeader
            icon={icon}
            title={title}
            subtitle={subtitle}
            actions={actions}
            onClose={onClose}
          />
          {!activeIsFullPage && railProps && railProps.steps.length > 1 && (
            <Show below="lg">
              <WizardStepLine {...railProps} />
            </Show>
          )}
          <Progress size="hairline" label="Wizard progress" value={displayProgress} />
          {activeIsFullPage ? (
            <Stack grow overflow="hidden" gap="none">
              {children}
            </Stack>
          ) : (
            <Stack grow overflow="hidden" gap="none">
              <Stack
                direction={{ base: 'vertical', lg: 'horizontal' }}
                grow
                overflow="hidden"
                gap="none"
              >
                {rail && (
                  // `contents` makes the wrapper transparent to flex layout so
                  // the rail and vertical separator are direct flex children of
                  // the row — required for the separator's h-full to resolve.
                  <Stack className="hidden lg:contents" gap="none">
                    {rail}
                    <Separator orientation="vertical" />
                  </Stack>
                )}
                <Stack grow overflow="hidden" gap="none">
                  <WizardHint hint={footerHint ? undefined : hint} variant={hintVariant} />
                  {children}
                  <Separator />
                  <FooterHintContext.Provider value={footerHint}>
                    {footer}
                  </FooterHintContext.Provider>
                </Stack>
              </Stack>
            </Stack>
          )}
        </Stack>
      </Modal>
    );
  },
);
WizardRoot.displayName = 'Wizard';

// ── Compound export ───────────────────────────────────────────────────────────

export const Wizard = Object.assign(WizardRoot, {
  Rail: WizardRail,
  Step: WizardStep,
  Success: WizardSuccess,
  ReviewStep: WizardReviewStep,
  ReviewCard: WizardReviewCard,
  Footer: WizardFooter,
});

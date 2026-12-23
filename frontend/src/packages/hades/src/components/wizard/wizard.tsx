'use client';

/** @tier 1 — Zero keelgate domain knowledge. Multi-step builder modal chrome: steps, step, review card, footer. */

import * as React from 'react';
import { Alert } from '../alert/alert';
import { Button } from '../button/button';
import { Card, CardContent, CardHeader } from '../card/card';
import { Collapsible, CollapsibleContent } from '../collapsible/collapsible';
import { ConfirmDialog } from '../confirm-dialog/confirm-dialog';
import { Icon } from '../icon/icon';
import { Stack } from '../layout/stack';
import { Modal, ModalAccessibleTitle } from '../modal/modal';
import { Popover, PopoverContent, PopoverTrigger } from '../popover/popover';
import { Separator } from '../separator/separator';
import { Show } from '../show/show';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '../tooltip/tooltip';
import { Heading, Text } from '../typography/typography';
import { cn } from '../../utils';
import type { IconName } from '../icon/icon';

// ── Interfaces ────────────────────────────────────────────────────────────────

export interface WizardStepItem {
  id: string;
  /** One or two words. */
  title: string;
}

export interface WizardStepsProps {
  /** Accessible name of the steps (e.g. "Create agent"). It is not drawn: the header says it. */
  label: string;
  steps: WizardStepItem[];
  current: number;
  /** Highest step index reached; steps beyond it are disabled. */
  maxVisited: number;
  onGoTo: (index: number) => void;
}

interface WizardHeaderProps {
  icon: IconName;
  title: string;
  subtitle?: string | undefined;
  steps?: React.ReactNode;
  actions?: React.ReactNode;
  onClose: () => void;
}

export interface WizardFooterProps {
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
  /** `icon` stands before the value, such as the mark of the product it names. */
  rows: { label: string; value: string; mono?: boolean; icon?: IconName | undefined }[];
  /** Renders an Edit button in the card header when provided. */
  onEdit?: () => void;
  /** Block-level content below the rows (e.g. a multi-line prompt block). */
  children?: React.ReactNode;
}

export interface WizardStepProps {
  children: React.ReactNode;
  /**
   * When true, the step fills the full modal body with no steps or footer.
   * Use for a pre-flow phase such as a kind picker; use `Wizard.Success` for the post-flow screen.
   * Like `Wizard.Success`, it is only recognised as a direct child of `<Wizard>`: wrapping it in a
   * fragment or a helper component leaves the steps and footer on screen.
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
  /** Must be a <Wizard.Steps> element. Omit when the active step is fullPage. */
  steps?: React.ReactElement<WizardStepsProps>;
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
  /**
   * The person has entered something that closing would throw away. The close button and Escape
   * then ask first.
   */
  dirty?: boolean;
  children: React.ReactNode;
}

// ── Sub-components ────────────────────────────────────────────────────────────

/** The error the root hands to its footer, and the id the footer's button is described by. */
const FooterHintContext = React.createContext<{ hint: string; id: string } | null>(null);

const WizardHeader = React.forwardRef<HTMLDivElement, WizardHeaderProps>(
  ({ icon, title, subtitle, steps, actions, onClose }, ref) => (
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
      <Icon name={icon} size="sm" color="subtle" label="" />
      <Text as="span" size="supporting" weight="heavy">
        {title}
      </Text>
      {steps}
      <Stack grow />
      {subtitle && (
        <Text as="span" size="micro" mono color="subtle">
          {subtitle}
        </Text>
      )}
      {/* The gap keeps the close button's focus ring off the text beside it. */}
      <Stack direction="horizontal" align="center" gap="cozy" className="pr-2">
        {actions}
        <Button variant="ghost" size="icon-sm" aria-label={`Close ${title}`} onClick={onClose}>
          <Icon name="close" />
        </Button>
      </Stack>
    </Stack>
  ),
);
WizardHeader.displayName = 'WizardHeader';

/**
 * The steps as small pips beside the title of the wizard: the current one is a longer pill, the
 * ones behind it take the text colour. The step's own heading says its name; a pip says it in a tooltip, and a
 * visited one goes back to its step. Hidden below lg, where WizardStepLine takes its place.
 *
 * The pips are one tab stop, on the current step. Arrow keys, Home and End move between them.
 */
const WizardSteps = React.forwardRef<HTMLDivElement, WizardStepsProps>(
  ({ label, steps, current, maxVisited, onGoTo }, ref) => {
    // The pip the arrows stand on, while the focus is among them.
    const [roving, setRoving] = React.useState<number | null>(null);
    const tabStop = roving ?? current;
    const move = (e: React.KeyboardEvent<HTMLButtonElement>, from: number) => {
      const to = {
        ArrowRight: (from + 1) % steps.length,
        ArrowLeft: (from - 1 + steps.length) % steps.length,
        Home: 0,
        End: steps.length - 1,
      }[e.key];
      if (to === undefined) return;
      e.preventDefault();
      e.currentTarget.parentElement?.querySelectorAll('button')[to]?.focus();
    };
    return (
      <Stack
        ref={ref}
        onBlur={(e: React.FocusEvent) => {
          if (!e.currentTarget.contains(e.relatedTarget)) setRoving(null);
        }}
        data-slot="wizard-steps"
        role="group"
        aria-label={label}
        direction="horizontal"
        align="center"
        gap="none"
        shrink={false}
        className="hidden lg:flex"
      >
        <TooltipProvider delayDuration={150}>
          {steps.map((s, i) => (
            <Tooltip key={s.id}>
              <TooltipTrigger asChild>
                {/* aria-disabled, not disabled: a step ahead still says its name. */}
                <button
                  type="button"
                  aria-label={s.title}
                  aria-current={i === current ? 'step' : undefined}
                  aria-disabled={i > maxVisited || undefined}
                  tabIndex={i === tabStop ? 0 : -1}
                  onFocus={() => setRoving(i)}
                  onKeyDown={(e) => move(e, i)}
                  onClick={() => {
                    if (i <= maxVisited) onGoTo(i);
                  }}
                  className={cn(
                    'group flex h-6 items-center rounded-md px-[5px] outline-none',
                    'focus-visible:shadow-[0_0_0_2px_var(--color-accent)]',
                    i > maxVisited && 'cursor-default',
                  )}
                >
                  <span
                    className={cn(
                      'block h-1.5 rounded-full transition-[width,background-color] duration-300 motion-reduce:transition-none',
                      i === current ? 'w-6 bg-accent' : 'w-1.5',
                      i < current && 'bg-foreground',
                      i > current && 'bg-control',
                      i > current && i <= maxVisited && 'group-hover:bg-foreground',
                    )}
                  />
                </button>
              </TooltipTrigger>
              <TooltipContent side="bottom">{s.title}</TooltipContent>
            </Tooltip>
          ))}
        </TooltipProvider>
      </Stack>
    );
  },
);
WizardSteps.displayName = 'WizardSteps';

/**
 * The steps on a narrow screen: one line, "Step 2 of 4: Sandbox", that opens a list of the steps
 * already visited. Rendered by WizardRoot below the lg breakpoint, for a wizard of two steps or
 * more.
 *
 * The list is a Popover, not a DropdownMenu: the Popover shares the Modal's dismissable layer, so
 * Escape closes the list and leaves the wizard open.
 */
const WizardStepLine = ({ steps, current, maxVisited, onGoTo }: WizardStepsProps) => {
  const textId = React.useId();
  const [open, setOpen] = React.useState(false);
  // Set by choosing another step: the focus then belongs to that step, not back on the line.
  const moved = React.useRef(false);
  return (
    <Stack data-slot="wizard-step-line" paddingInline="snug" paddingBottom="snug" shrink={false}>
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
          onCloseAutoFocus={(e) => {
            if (moved.current) e.preventDefault();
            moved.current = false;
          }}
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
                  moved.current = i !== current;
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
 * Pass `fullPage` to fill the entire modal body with no steps or footer —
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
 * modal body like `Wizard.Step fullPage`, so the steps and footer are hidden while it is a direct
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
                <Stack
                  direction="horizontal"
                  align="center"
                  justify="end"
                  gap="snug"
                  grow
                  minWidth="none"
                  style={{ overflowWrap: 'anywhere' }}
                >
                  {row.icon && <Icon name={row.icon} size="2xs" />}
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

        {/* Mobile: two-thirds continue cell (full-width when no back); Desktop: continue on the right */}
        <Stack
          direction="horizontal"
          align="center"
          gap="comfortable"
          className={`basis-0 lg:[flex-grow:0] lg:basis-auto${onBack ? ' [flex-grow:2]' : ' [flex-grow:1]'}`}
        >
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
 * Full builder modal: owns the Modal shell and lays out the header with the steps, the scrollable
 * content and the footer, in one column.
 *
 * Pass `open`, `onClose`, `icon`, and `title` as props. Children should be
 * one or more Wizard.Step (or Wizard.ReviewStep) elements, or a Wizard.Success. When a
 * Wizard.Step with `fullPage` or a Wizard.Success is a direct child, the steps and
 * footer are hidden.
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
      steps,
      footer,
      hint,
      hintVariant = 'error',
      dirty = false,
      children,
    },
    ref,
  ) => {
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

    const stepsProps = steps?.props;
    const showSteps = !activeIsFullPage && stepsProps !== undefined && stepsProps.steps.length > 1;

    const [asking, setAsking] = React.useState(false);
    const requestClose = () => {
      if (dirty) setAsking(true);
      else onClose();
    };

    // After a change of step the focus goes to its heading, so that a screen reader says where the
    // person is. Not on opening, which starts on the dialog, nor on Wizard.Success, which sees to
    // itself.
    const bodyRef = React.useRef<HTMLDivElement>(null);
    const position = activeIsFullPage ? 'full' : (stepsProps?.current ?? 0);
    const shown = React.useRef(position);
    React.useEffect(() => {
      if (shown.current === position) return;
      shown.current = position;
      const body = bodyRef.current;
      if (!body || body.querySelector('[data-slot="wizard-success"]')) return;
      const heading = body.querySelector<HTMLElement>('h1, h2, h3, h4');
      if (!heading) return;
      heading.tabIndex = -1;
      heading.style.outline = 'none';
      heading.focus();
    }, [position]);

    return (
      <Modal open={open} onClose={requestClose} size="wizard" dismissOnOutsideClick={false}>
        <ModalAccessibleTitle>{title}</ModalAccessibleTitle>
        <Stack ref={ref} data-slot="wizard" grow overflow="hidden" gap="none">
          <WizardHeader
            icon={icon}
            title={title}
            subtitle={subtitle}
            steps={showSteps ? steps : undefined}
            actions={actions}
            onClose={requestClose}
          />
          {showSteps && (
            <Show below="lg">
              <WizardStepLine {...stepsProps} />
            </Show>
          )}
          <Separator />
          <Stack ref={bodyRef} grow overflow="hidden" gap="none">
            {!activeIsFullPage && (
              <WizardHint hint={footerHint ? undefined : hint} variant={hintVariant} />
            )}
            {children}
            {!activeIsFullPage && (
              <>
                <Separator />
                <FooterHintContext.Provider value={footerHint}>{footer}</FooterHintContext.Provider>
              </>
            )}
          </Stack>
        </Stack>
        {/* Inside the wizard's dialog, so that it lies on top of it and Escape closes it first. */}
        <ConfirmDialog
          open={asking}
          onClose={() => setAsking(false)}
          title="Discard your changes?"
          description="What you entered here is lost."
          confirmLabel="Discard"
          onConfirm={() => {
            setAsking(false);
            onClose();
          }}
        />
      </Modal>
    );
  },
);
WizardRoot.displayName = 'Wizard';

// ── Compound export ───────────────────────────────────────────────────────────

export const Wizard = Object.assign(WizardRoot, {
  Steps: WizardSteps,
  Step: WizardStep,
  Success: WizardSuccess,
  ReviewStep: WizardReviewStep,
  ReviewCard: WizardReviewCard,
  Footer: WizardFooter,
});

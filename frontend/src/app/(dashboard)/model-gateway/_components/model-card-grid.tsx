'use client';

import {
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  Grid,
  Heading,
  Icon,
  Stack,
  Text,
} from '@keelgate/hades';
import type { ModelRow } from '../_types';
import { AvailabilityDot } from './availability-dot';
import { BadgeList } from './badge-list';
import { NonTokenPriceHint, PriceSummary } from './price-summary';

// ── ModelCard ──────────────────────────────────────────────────────────────────

interface ModelCardProps {
  model: ModelRow;
  onRemove?: (id: string) => void;
  onSelect?: (model: ModelRow) => void;
}

function ModelCard({ model, onRemove, onSelect }: ModelCardProps) {
  const pricing = model.pricing;
  return (
    <Stack minWidth="none">
      <Card
        column
        interactive={!!onSelect}
        role={onSelect ? 'button' : undefined}
        tabIndex={onSelect ? 0 : undefined}
        aria-label={onSelect ? `View details for ${model.name}` : undefined}
        onClick={() => onSelect?.(model)}
        onKeyDown={(e) => {
          if (!onSelect || e.target !== e.currentTarget) return;
          if (e.key === 'Enter' || e.key === ' ') {
            e.preventDefault();
            onSelect(model);
          }
        }}
      >
        <CardHeader compact>
          <Stack direction="horizontal" align="start" justify="between" gap="snug" grow>
            <Stack gap="none" minWidth="none" grow>
              <CardTitle>{model.name}</CardTitle>
              <Text size="caption" color="muted" mono truncate title={model.id}>
                {model.id}
              </Text>
            </Stack>
            {onRemove && (
              <Button
                variant="ghost"
                size="icon"
                aria-label="Remove from favourites"
                onClick={(e) => {
                  e.stopPropagation();
                  onRemove(model.id);
                }}
              >
                <Icon name="heart" size="2xs" color="accent" filled />
              </Button>
            )}
          </Stack>
        </CardHeader>
        <CardContent>
          <Stack gap="snug">
            <Stack direction="horizontal" align="center" justify="between" gap="snug">
              <Stack direction="horizontal" align="center" gap="snug">
                <AvailabilityDot status={model.status} />
                <Text size="caption" color="muted">
                  {model.status === 'available' ? 'Available' : 'Unavailable'}
                </Text>
              </Stack>
              {pricing?.non_token_only ? (
                <NonTokenPriceHint label="Non-token pricing — see model details" />
              ) : pricing ? (
                <PriceSummary
                  input={pricing.effective_input_cost_per_1m ?? 0}
                  output={pricing.effective_output_cost_per_1m ?? 0}
                />
              ) : (
                <Text size="caption" color="muted">
                  —
                </Text>
              )}
            </Stack>

            {model.capabilities.length > 0 || model.dialects.length > 0 ? (
              <BadgeList values={[...model.capabilities, ...model.dialects]} max={4} />
            ) : null}

            {model.input_modalities.length > 0 || model.output_modalities.length > 0 ? (
              <Text size="caption" color="subtle" mono truncate>
                {model.input_modalities.join(', ')} → {model.output_modalities.join(', ')}
              </Text>
            ) : null}
          </Stack>
        </CardContent>
      </Card>
    </Stack>
  );
}

// ── ModelCardGrid ──────────────────────────────────────────────────────────────

interface ModelCardGridProps {
  /** Model rows to display. */
  models: ModelRow[];
  /** When provided the grid is interactive: each card shows a remove button. */
  onRemove?: (id: string) => void;
  /** Called when a card is clicked — opens the detail modal. */
  onSelect?: (model: ModelRow) => void;
  title?: string;
  description?: string;
}

export function ModelCardGrid({
  models,
  onRemove,
  onSelect,
  title = 'Favourites',
  description,
}: ModelCardGridProps) {
  if (models.length === 0) return null;

  return (
    <Stack gap="snug">
      <Stack gap="none">
        <Heading variant="section">{title}</Heading>
        {description && (
          <Text size="supporting" color="muted">
            {description}
          </Text>
        )}
      </Stack>

      <Grid cols={{ base: 1, md: 2, xl: 3 }} gap="snug">
        {models.map((model) => (
          <ModelCard key={model.id} model={model} onRemove={onRemove} onSelect={onSelect} />
        ))}
      </Grid>
    </Stack>
  );
}

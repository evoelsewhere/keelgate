/** @tier 3 — model-gateway-scoped. The price cells of the model, virtual model and provider tables. */
import {
  Badge,
  Button,
  Icon,
  Stack,
  Text,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@keelgate/hades';
import { fmtCost } from '@keelgate/utils';

/** Nothing is known about the price, which is not the same as free. */
export function UnknownPrice() {
  return (
    <Stack direction="horizontal" align="center" gap="tight">
      <Icon name="alert-circle" size="2xs" color="muted" />
      <Text size="caption" color="muted">
        Unknown
      </Text>
    </Stack>
  );
}

/** A model billed by image, request, second or audio has no token price to show. */
export function NonTokenPriceHint({ label }: { label: string }) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button variant="muted" size="icon-sm" aria-label={label}>
          <Icon name="info" size="2xs" color="muted" />
        </Button>
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}

export interface PriceSummaryProps {
  /** Input and output price per 1M tokens, in USD. */
  input: number;
  output: number;
  /** The model also bills in a dimension other than tokens. */
  otherDims?: boolean;
  /** The price is a platform override, not the synced one. */
  override?: boolean;
}

/** The input price first, as the figure to compare, and the output price under it. */
export function PriceSummary({
  input,
  output,
  otherDims = false,
  override = false,
}: PriceSummaryProps) {
  return (
    <Stack gap="none">
      <Stack direction="horizontal" align="center" gap="tight">
        <Text size="supporting" mono tabular>
          {fmtCost(input)}/1M
        </Text>
        {override ? (
          <Badge variant="outline" size="sm">
            override
          </Badge>
        ) : null}
      </Stack>
      <Text size="caption" color="muted" mono tabular>
        out: {fmtCost(output)}/1M
      </Text>
      {otherDims ? (
        <Text size="caption" color="muted">
          + other dims
        </Text>
      ) : null}
    </Stack>
  );
}

/** One line for a card: "$3.00 in · $15.00 out /1M", or why there is no such line. */
export function priceLine(
  prices: { input: number; output: number } | null,
  nonTokenOnly: boolean,
): string {
  if (nonTokenOnly) return 'Non-token pricing';
  if (!prices) return 'Unknown';
  return `${fmtCost(prices.input)} in · ${fmtCost(prices.output)} out /1M`;
}

'use client';

/**
 * @tier 3 — environments-scoped. The environment wizard's image and size options: a searchable list
 * of sandbox images shown a few at a time, and the size presets with their numbers.
 */

import { useState } from 'react';
import NextLink from 'next/link';
import {
  Anchor,
  Badge,
  Button,
  FormField,
  Grid,
  Icon,
  Input,
  RadioGroup,
  RadioGroupItem,
  SectionLabel,
  Stack,
  StatusDot,
  Text,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@keelgate/hades';
import type { EnvironmentSizes, SandboxImage } from '@keelgate/shared/api';
import { OptionRow } from '@keelgate/components';
import { ExternalLink } from '@keelgate/components/links';
import { APP_ROUTES } from '@keelgate/lib/routing/routes';
import { BASE_IMAGE_NAME, imageProblem } from '@keelgate/lib/environments';
import { ImageWarning } from './image-warning';
import {
  PRESET_OPTIONS,
  SIZE_FIELDS,
  UNIT,
  customError,
  presetsFor,
  toAmount,
  sizeLine,
  withUnit,
  type Preset,
  type SizeChoice,
  type SizeKey,
} from './environment-size';

export const SANDBOX_INTRO =
  'Agents run commands, builds and tests inside the sandbox. The image decides which tools are installed.';

/** Images shown before "Show more", and added by each press of it. */
const PAGE = 5;

const TWO_LINES = {
  display: '-webkit-box',
  WebkitLineClamp: 2,
  WebkitBoxOrient: 'vertical',
  overflow: 'hidden',
} as const;

const WARM_BADGE = (
  <Tooltip>
    <TooltipTrigger asChild>
      <Badge variant="healthy" size="sm">
        Warm
      </Badge>
    </TooltipTrigger>
    <TooltipContent>Already downloaded, which makes sandboxes start quickly.</TooltipContent>
  </Tooltip>
);

/** What tells one image from another: why it cannot be used, what it holds and where it is. */
function ImageDetail({ image }: { image: SandboxImage }) {
  const address = image.digest ? `${image.image}@${image.digest}` : image.image;
  return (
    <Stack gap="tight" minWidth="none">
      {!image.valid && <ImageWarning problem={image.problem ?? ''} />}
      {image.description && (
        <Text size="caption" color="muted" title={image.description} style={TWO_LINES}>
          {image.description}
        </Text>
      )}
      <Text size="micro" mono color="subtle" title={address} style={{ overflowWrap: 'anywhere' }}>
        {image.image}
      </Text>
    </Stack>
  );
}

/** The image choice: the images as options, or a note when only the base image exists. */
export function ImageChoice({
  images,
  value,
  onChange,
}: {
  /** Registered sandbox images, or null when the list did not load. */
  images: SandboxImage[] | null;
  value: string;
  onChange: (name: string) => void;
}) {
  const [query, setQuery] = useState('');
  const [limit, setLimit] = useState(PAGE);
  if (images === null) {
    return (
      <Text size="caption" color="muted">
        Could not load the registered images.
      </Text>
    );
  }
  // A new tab, so that what the wizard holds is not lost.
  const manage = (
    <Anchor asChild size="sm">
      <NextLink href={APP_ROUTES.sandboxImages} target="_blank">
        Add an image under Sandbox images
      </NextLink>
    </Anchor>
  );
  const onlyBase = images.length === 1 && images[0]?.name === BASE_IMAGE_NAME;
  const chosen = images.find((i) => i.name === value);
  const wanted = query.trim().toLowerCase();
  const found = images.filter((image) =>
    [image.name, image.description ?? '', image.image].some((v) =>
      v.toLowerCase().includes(wanted),
    ),
  );
  // The chosen image stays in view, so neither the search nor the length of the list hides it.
  const first = found.slice(0, limit);
  const shown = chosen && !first.includes(chosen) ? [chosen, ...first] : first;

  return (
    <Stack gap="snug">
      <SectionLabel>Sandbox image</SectionLabel>
      {!chosen && (
        <Stack direction="horizontal" align="center" gap="tight">
          <StatusDot status="error" size="sm" />
          <Text as="span" size="caption" color="muted">
            {value}: {imageProblem(value, images)}
          </Text>
        </Stack>
      )}
      {onlyBase ? (
        <Text size="caption" color="muted">
          Only the base image is available. Platform teams can register more.{' '}
          <ExternalLink url="https://github.com/evoelsewhere/keelgate/blob/main/docs/guides/create-an-environment.md#register-a-sandbox-image">
            Read the sandbox image guide
          </ExternalLink>{' '}
          {manage}
        </Text>
      ) : (
        <>
          {images.length > PAGE && (
            <Input
              type="search"
              value={query}
              onChange={(e) => {
                setQuery(e.target.value);
                setLimit(PAGE);
              }}
              placeholder="Search images"
              aria-label="Search images"
              startAdornment={<Icon name="search" size="2xs" label="" />}
            />
          )}
          <RadioGroup value={value} onValueChange={onChange} aria-label="Sandbox image">
            {/* The group is a grid, whose cell would otherwise grow to the longest address. */}
            <Stack gap="snug" minWidth="none">
              {shown.map((image) => (
                <OptionRow
                  key={image.name}
                  control={
                    <RadioGroupItem
                      value={image.name}
                      aria-label={image.name}
                      disabled={!image.valid}
                    />
                  }
                  title={image.name}
                  detail={<ImageDetail image={image} />}
                  trailing={image.warm ? WARM_BADGE : undefined}
                  selected={image.name === value}
                  disabled={!image.valid}
                  onSelect={() => onChange(image.name)}
                />
              ))}
            </Stack>
          </RadioGroup>
          {found.length === 0 && (
            <Text size="caption" color="muted">
              No images match.
            </Text>
          )}
          {images.length > PAGE && found.length > 0 && (
            <Stack direction="horizontal" align="center" justify="between" gap="snug">
              <Text size="caption" color="subtle" tabular>
                {Math.min(limit, found.length)} of {found.length}
              </Text>
              {found.length > limit && (
                <Button variant="ghost" size="sm" onClick={() => setLimit((n) => n + PAGE)}>
                  Show more
                </Button>
              )}
            </Stack>
          )}
          <Text size="caption" color="muted">
            {manage}
          </Text>
        </>
      )}
    </Stack>
  );
}

/** The size presets as options, and the three fields of a size of one's own. */
export function SizeOptions({
  sizes,
  value,
  onChange,
}: {
  sizes: EnvironmentSizes;
  value: SizeChoice;
  onChange: (next: SizeChoice) => void;
}) {
  const presets = presetsFor(sizes);
  const max = (key: SizeKey) => Math.round(toAmount(key, sizes.max[key]) * 100) / 100;
  const setPreset = (preset: string) => onChange({ ...value, preset: preset as Preset });

  return (
    <Stack gap="snug">
      <SectionLabel>Size</SectionLabel>
      <RadioGroup value={value.preset} onValueChange={setPreset} aria-label="Size preset">
        <Stack gap="snug">
          {PRESET_OPTIONS.map((option) => {
            const values = option.value === 'custom' ? undefined : presets[option.value];
            return (
              <OptionRow
                key={option.value}
                control={<RadioGroupItem value={option.value} aria-label={option.label} />}
                title={option.label}
                detail={values ? sizeLine(values) : 'Choose your own values'}
                meta={option.value === 'medium' ? 'Default' : undefined}
                selected={value.preset === option.value}
                onSelect={() => setPreset(option.value)}
              >
                {option.value === 'custom' && value.preset === 'custom' && (
                  <Stack padding="cozy">
                    <Grid cols={{ base: 1, sm: 3 }} gap="cozy">
                      {SIZE_FIELDS.map((field) => {
                        const error = customError(value, sizes, field.key);
                        return (
                          <FormField
                            key={field.key}
                            id={`size-${field.key}`}
                            label={field.label}
                            hint={`${field.purpose} Maximum ${withUnit(field.key, max(field.key))}.`}
                            error={error}
                          >
                            <Input
                              id={`size-${field.key}`}
                              type="number"
                              inputMode="decimal"
                              min={0}
                              max={max(field.key)}
                              step={field.key === 'cpu' ? 0.5 : 1}
                              value={value.custom[field.key]}
                              onChange={(e) =>
                                onChange({
                                  ...value,
                                  custom: { ...value.custom, [field.key]: e.target.value },
                                })
                              }
                              placeholder={String(
                                Math.round(toAmount(field.key, sizes.default[field.key]) * 100) /
                                  100,
                              )}
                              hasError={error !== undefined}
                              endAdornment={UNIT[field.key]}
                            />
                          </FormField>
                        );
                      })}
                    </Grid>
                  </Stack>
                )}
              </OptionRow>
            );
          })}
        </Stack>
      </RadioGroup>
    </Stack>
  );
}

'use client';

/** @tier 3 — agents-scoped. Attaches environments to an agent and marks the
 * default. Used by the builder wizard and the detail Configuration tab. */

import { useEffect, useState } from 'react';
import { Alert, Button, Checkbox, Stack, Text } from '@keelgate/hades';
import { OptionRow, SoftwareChips } from '@keelgate/components';
import { useBrand } from '@keelgate/theme/brand-provider';
import type { Environment, SoftwareCatalog } from '@keelgate/shared/api';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { sizeLabel } from '@keelgate/lib/environments';
import { setDefaultEnvironment, toggleEnvironment } from '../../_types';
import type { AgentEnvironment } from '../../_types';

/** The catalogue, for the names of the software. Without it a chip shows the entry's key. */
function useSoftwareNames(needed: boolean): SoftwareCatalog | null {
  const [catalog, setCatalog] = useState<SoftwareCatalog | null>(null);
  useEffect(() => {
    if (!needed) return;
    let current = true;
    void fetch(ApiRoute.environmentSoftware.get())
      .then((res) => (res.ok ? res.json() : null))
      .then((body: { data?: SoftwareCatalog } | null) => current && setCatalog(body?.data ?? null))
      .catch(() => undefined);
    return () => {
      current = false;
    };
  }, [needed]);
  return catalog;
}

export function EnvironmentsCard({
  environments,
  value,
  onChange,
  loading = false,
  error,
}: {
  /** Every environment in the tenant. */
  environments: Environment[];
  /** The agent's attached environments. */
  value: AgentEnvironment[];
  onChange: (next: AgentEnvironment[]) => void;
  /** True until the tenant's environments load. Until then every attached environment would look deleted. */
  loading?: boolean;
  /** Set when the tenant's environments failed to load. */
  error?: string | null;
}) {
  const { productName } = useBrand();
  const catalog = useSoftwareNames(environments.some((e) => (e.software ?? []).length > 0));
  const attached = new Map(value.map((e) => [e.environment_id, e.is_default]));
  // A restored draft can hold a deleted environment. Listing it lets the user detach it.
  const missing = value.filter((v) => !environments.some((e) => e.id === v.environment_id));
  const summary =
    value.length === 0
      ? `None attached. The agent runs on the ${productName} base image at the default size.`
      : value.length === 1
        ? 'The agent runs in this environment.'
        : `${value.length} attached. The agent starts in the default and can switch to another.`;

  return (
    <Stack gap="snug">
      {/* Both forms head this block themselves. */}
      <Text size="caption" color="muted">
        {summary}
      </Text>

      {loading ? (
        <Text size="supporting" color="muted">
          Loading environments.
        </Text>
      ) : error ? (
        <Alert variant="error">Environments failed to load: {error}</Alert>
      ) : environments.length === 0 && missing.length === 0 ? (
        <Text size="supporting" color="muted">
          No environments exist yet. Create one on the Environments page.
        </Text>
      ) : (
        <Stack gap="snug">
          {environments.map((env) => {
            const isAttached = attached.has(env.id);
            const isDefault = attached.get(env.id) === true;
            const toggle = () => onChange(toggleEnvironment(value, env.id));
            return (
              <OptionRow
                key={env.id}
                title={env.name}
                detail={
                  <Stack gap="tight">
                    <Text as="span" size="caption" color="muted">
                      {[env.sandbox_image, sizeLabel(env.size)].filter(Boolean).join(', ')}
                    </Text>
                    <SoftwareChips software={env.software ?? []} catalog={catalog} limit={4} />
                  </Stack>
                }
                meta={isDefault && value.length > 1 ? 'Default' : undefined}
                selected={isAttached}
                onSelect={toggle}
                control={<Checkbox checked={isAttached} onChange={toggle} aria-label={env.name} />}
                trailing={
                  isAttached &&
                  !isDefault && (
                    <Button
                      variant="ghost"
                      size="sm"
                      onClick={() => onChange(setDefaultEnvironment(value, env.id))}
                      aria-label={`Make ${env.name} the default`}
                    >
                      Make default
                    </Button>
                  )
                }
              />
            );
          })}
          {missing.map((m) => {
            const remove = () => onChange(toggleEnvironment(value, m.environment_id));
            return (
              <OptionRow
                key={m.environment_id}
                title="Deleted environment"
                detail="It no longer exists. Clear it to save the agent."
                selected
                onSelect={remove}
                control={<Checkbox checked onChange={remove} aria-label="Deleted environment" />}
              />
            );
          })}
        </Stack>
      )}
    </Stack>
  );
}

/** @tier 3 — budgets-page-scoped. Promote to src/components/ if a second feature needs this. */
'use client';

import { useCallback, useState } from 'react';
import { useRouter } from 'next/navigation';
import {
  Button,
  ButtonGroup,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  Icon,
  Input,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Progress,
  Stack,
  Text,
} from '@keelgate/hades';
import { useHasScope } from '../../../_components/permissions-provider';
import { fmtUsd, fmtWindowSuffix } from '@keelgate/utils';
import {
  upsertTenantBudgetAction,
  deleteTenantBudgetAction,
} from '../../../policy/_actions/tenant-budget';
import type { TenantCapStatus } from '../../_types';
import { ManagedInGitBadge, PermissionHint } from '@keelgate/components';
import { StatusLabel } from '../../_components/analytics/status-label';
import { StatusNotice } from '../../_components/analytics/status-notice';
import { NEAR_LIMIT_THRESHOLD } from './budget-principal-format';

interface TenantCapCardProps {
  cap: TenantCapStatus | null;
  /** The budget is declared on the tenant's resource: read-only here. */
  declared?: boolean;
}

export function TenantCapCard({ cap, declared = false }: TenantCapCardProps) {
  const router = useRouter();
  const canWrite = useHasScope('platform:budgets:write');
  const [editing, setEditing] = useState(false);

  const nearLimit =
    cap !== null && cap.limit_usd > 0 && cap.spend_usd / cap.limit_usd >= NEAR_LIMIT_THRESHOLD;

  return (
    <Card column>
      <CardHeader compact icon={<Icon name="dollar-sign" />}>
        <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
          <CardTitle>Tenant Cap</CardTitle>
          {declared ? (
            <ManagedInGitBadge />
          ) : (
            <PermissionHint allowed={canWrite} action="change the tenant cap">
              <Button
                variant="ghost"
                size="sm"
                responsiveSize="lg"
                disabled={!canWrite}
                onClick={() => setEditing(true)}
              >
                {cap ? 'Edit' : 'Set cap'}
              </Button>
            </PermissionHint>
          )}
        </Stack>
      </CardHeader>
      <CardContent>
        {cap ? (
          <Stack gap="snug">
            {cap.reached && (
              <StatusNotice tone="error">
                Tenant cap reached. All inference is blocked, for every principal type, until the
                next period or a raised cap.
              </StatusNotice>
            )}
            <Stack direction="horizontal" align="baseline" justify="between" gap="snug" wrap>
              <Text size="supporting" color="muted">
                All principals&apos; spend, {cap.reset_cadence} window
              </Text>
              <Text size="supporting" color="foreground" mono tabular>
                {fmtUsd(cap.spend_usd)} / {fmtUsd(cap.limit_usd)}
                {fmtWindowSuffix(cap.reset_cadence)}
              </Text>
            </Stack>
            <Progress
              value={cap.spend_usd}
              max={cap.limit_usd}
              label="Tenant cap utilisation"
              showValue
            />
            {!cap.reached && nearLimit && <StatusLabel status="degraded">Near the cap</StatusLabel>}
            <Text size="supporting" color="subtle">
              Blocks all inference at the limit, for every principal type, until the period resets.
            </Text>
          </Stack>
        ) : (
          <Text size="supporting" color="muted">
            No tenant cap configured. All spend in the tenant rolls up against the cap; every
            principal type is blocked when it is reached.
          </Text>
        )}
      </CardContent>

      {editing && (
        <TenantCapModal
          cap={cap}
          onClose={() => setEditing(false)}
          onSaved={() => {
            setEditing(false);
            router.refresh();
          }}
        />
      )}
    </Card>
  );
}

function TenantCapModal({
  cap,
  onClose,
  onSaved,
}: {
  cap: TenantCapStatus | null;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [limitUSD, setLimitUSD] = useState(cap ? String(cap.limit_usd) : '');
  const [cadence, setCadence] = useState(cap?.reset_cadence ?? 'monthly');
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState<string | null>(null);

  const parsed = parseFloat(limitUSD);
  const valid = !Number.isNaN(parsed) && parsed > 0;

  const save = useCallback(async () => {
    setSubmitting(true);
    setSubmitError(null);
    const result = await upsertTenantBudgetAction(parsed, cadence);
    if (result.ok) {
      onSaved();
    } else {
      setSubmitError(result.message);
    }
    setSubmitting(false);
  }, [parsed, cadence, onSaved]);

  const remove = useCallback(async () => {
    setSubmitting(true);
    setSubmitError(null);
    const result = await deleteTenantBudgetAction();
    if (result.ok) {
      onSaved();
    } else {
      setSubmitError(result.message);
    }
    setSubmitting(false);
  }, [onSaved]);

  return (
    <Modal open onClose={onClose} size="md">
      <ModalHeader title={cap ? 'Edit Tenant Cap' : 'Set Tenant Cap'} />
      <ModalBody flushY>
        <Stack gap="comfortable">
          <Stack gap="tight">
            <Text size="caption" weight="emphasis">
              Limit
            </Text>
            <Stack direction={{ base: 'vertical', sm: 'horizontal' }} gap="snug">
              <Stack direction="horizontal" align="center" gap="snug" grow>
                <Text size="caption" color="muted">
                  $
                </Text>
                <Input
                  type="number"
                  placeholder="e.g. 2000"
                  aria-label="Limit in US dollars"
                  value={limitUSD}
                  onChange={(e) => setLimitUSD(e.target.value)}
                />
              </Stack>
              <ButtonGroup role="group" aria-label="Reset window">
                <Button
                  variant="outline-muted"
                  size="sm"
                  responsiveSize="lg"
                  selected={cadence === 'weekly'}
                  onClick={() => setCadence('weekly')}
                >
                  Weekly
                </Button>
                <Button
                  variant="outline-muted"
                  size="sm"
                  responsiveSize="lg"
                  selected={cadence === 'monthly'}
                  onClick={() => setCadence('monthly')}
                >
                  Monthly
                </Button>
              </ButtonGroup>
            </Stack>
          </Stack>
          {submitError && <StatusNotice tone="error">{submitError}</StatusNotice>}
        </Stack>
      </ModalBody>
      <ModalFooter>
        {cap && (
          <Button
            variant="outline"
            size="sm"
            responsiveSize="lg"
            onClick={() => void remove()}
            disabled={submitting}
          >
            Remove Cap
          </Button>
        )}
        <Button
          variant="outline"
          size="sm"
          responsiveSize="lg"
          onClick={onClose}
          disabled={submitting}
        >
          Cancel
        </Button>
        <Button
          size="sm"
          responsiveSize="lg"
          onClick={() => void save()}
          disabled={submitting || !valid}
        >
          {submitting ? 'Saving...' : 'Save Cap'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

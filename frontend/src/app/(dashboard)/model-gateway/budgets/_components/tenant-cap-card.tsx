/** @tier 3 — budgets-page-scoped. The tenant's cap: one row of the figures block, and its dialog. */
'use client';

import { useCallback, useState } from 'react';
import {
  Alert,
  Button,
  ButtonGroup,
  Card,
  CardContent,
  Input,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Progress,
  Stack,
  Text,
} from '@keelgate/hades';
import { ManagedInGitBadge, PermissionHint, useNow } from '@keelgate/components';
import { fmtUsd } from '@keelgate/utils';
import {
  upsertTenantBudgetAction,
  deleteTenantBudgetAction,
} from '../../../policy/_actions/tenant-budget';
import type { TenantCapStatus } from '../../_types';
import { limitWords, NEAR_LIMIT_THRESHOLD } from './budget-principal-format';
import { StateWords } from './state-words';

interface TenantCapCardProps {
  cap: TenantCapStatus | null;
  /** The budget is declared on the tenant's resource: read-only here. */
  declared?: boolean;
  canWrite: boolean;
  onEdit: () => void;
}

export function TenantCapCard({ cap, declared = false, canWrite, onEdit }: TenantCapCardProps) {
  const now = useNow();
  // Budget windows run in UTC.
  const month = new Date(now).toLocaleDateString('en-US', { month: 'long', timeZone: 'UTC' });
  const share = cap && cap.limit_usd > 0 ? cap.spend_usd / cap.limit_usd : 0;

  return (
    <Card>
      <CardContent padded>
        {cap ? (
          <Stack
            direction={{ base: 'vertical', md: 'horizontal' }}
            gap="cozy"
            style={{ alignItems: 'stretch' }}
          >
            <Text size="supporting" weight="strong">
              Tenant cap, {cap.reset_cadence === 'weekly' ? 'this week' : month}
            </Text>
            <Stack grow minWidth="none" justify="center">
              <Progress
                value={cap.spend_usd}
                max={cap.limit_usd}
                size="sm"
                showValue
                label="Share of the tenant cap used"
              />
            </Stack>
            <Text size="supporting" tabular>
              {fmtUsd(cap.spend_usd)} of {limitWords(cap.limit_usd, cap.reset_cadence)}
            </Text>
            {!cap.reached && share >= NEAR_LIMIT_THRESHOLD && <StateWords state="near" />}
            {declared && <ManagedInGitBadge />}
          </Stack>
        ) : (
          <Stack direction="horizontal" align="center" justify="between" gap="cozy" wrap>
            <Stack gap="tight">
              <Text size="supporting" weight="strong">
                No tenant cap
              </Text>
              <Text size="supporting" color="muted">
                Nothing limits what the tenant as a whole can spend.
              </Text>
            </Stack>
            {declared ? (
              <ManagedInGitBadge />
            ) : (
              <PermissionHint allowed={canWrite} action="change the tenant cap">
                <Button variant="outline" disabled={!canWrite} onClick={onEdit}>
                  Set a tenant cap
                </Button>
              </PermissionHint>
            )}
          </Stack>
        )}
      </CardContent>
    </Card>
  );
}

export function TenantCapModal({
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
      <ModalHeader
        title={cap ? 'Edit the tenant cap' : 'Set a tenant cap'}
        description="At the cap, every request of the tenant is blocked until the next period."
      />
      <ModalBody flushY>
        <Stack gap="comfortable">
          <Stack gap="tight">
            <Text size="caption" weight="emphasis">
              Limit, US dollars
            </Text>
            <Stack direction={{ base: 'vertical', sm: 'horizontal' }} gap="snug">
              <Stack grow>
                <Input
                  type="number"
                  placeholder="e.g. 2000"
                  aria-label="Limit in US dollars"
                  value={limitUSD}
                  onChange={(e) => setLimitUSD(e.target.value)}
                />
              </Stack>
              <ButtonGroup role="group" aria-label="Period">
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
          {submitError && <Alert variant="error">{submitError}</Alert>}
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
            Remove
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
          {submitting ? 'Saving…' : 'Save'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

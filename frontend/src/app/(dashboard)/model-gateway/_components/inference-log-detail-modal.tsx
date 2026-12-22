'use client';

import { CopyField, Modal, ModalBody, ModalHeader, Text } from '@keelgate/hades';
import { useTimeZone } from '@keelgate/components';
import type { InferenceUsageRecord } from '../_types';
import { fmtCost, fmtDate, fmtNum, fmtTime } from '@keelgate/utils';
import { getInferenceStatusVariant, fmtInferenceStatus } from '../_utils';
import { DetailRow, DetailSection } from './detail-section';
import { StatusLabel } from './status-label';

/** A value in the mono face, for the rows that hold an identifier or a figure. */
function Mono({ children, strong = false }: { children: React.ReactNode; strong?: boolean }) {
  return (
    <Text size="supporting" mono tabular weight={strong ? 'emphasis' : 'regular'}>
      {children}
    </Text>
  );
}

// ── InferenceLogDetailModal ───────────────────────────────────────────────────

interface InferenceLogDetailModalProps {
  record: InferenceUsageRecord | null;
  keyName?: string;
  onClose: () => void;
}

export function InferenceLogDetailModal({
  record,
  keyName,
  onClose,
}: InferenceLogDetailModalProps) {
  const timeZone = useTimeZone();
  return (
    <Modal open={!!record} onClose={onClose} size="lg">
      {record && (
        <>
          <ModalHeader
            title="Request detail"
            description={`${fmtDate(record.created_at, timeZone)} at ${fmtTime(record.created_at, timeZone)} · click any field to copy`}
          />

          <ModalBody flush gapless constrained>
            {/* The outcome and the figures that decide whether to look further come first. */}
            <DetailSection title="Outcome">
              <DetailRow label="Status">
                <StatusLabel status={getInferenceStatusVariant(record.status)}>
                  {fmtInferenceStatus(record.status)}
                </StatusLabel>
              </DetailRow>
              <DetailRow label="Latency">
                <Mono>{record.latency_ms}ms</Mono>
              </DetailRow>
              <DetailRow label="Estimated cost">
                <Mono strong>{fmtCost(record.estimated_cost_usd)}</Mono>
              </DetailRow>
              {record.error_code && (
                <DetailRow label="Error code">
                  <Mono>{record.error_code}</Mono>
                </DetailRow>
              )}
              {record.failure_details?.provider_http_status !== undefined && (
                <DetailRow label="HTTP status">
                  <Mono>{record.failure_details.provider_http_status}</Mono>
                </DetailRow>
              )}
              {record.failure_details?.provider_error_type && (
                <DetailRow label="Error type">
                  <Mono>{record.failure_details.provider_error_type}</Mono>
                </DetailRow>
              )}
              {record.failure_details?.provider_error_message && (
                <CopyField
                  label="Provider message"
                  value={record.failure_details.provider_error_message}
                  mono
                  wrap
                />
              )}
            </DetailSection>

            <DetailSection title="Tokens">
              <DetailRow label="Input tokens">
                <Mono>{fmtNum(record.prompt_tokens)}</Mono>
              </DetailRow>
              <DetailRow label="Output tokens">
                <Mono>{fmtNum(record.completion_tokens)}</Mono>
              </DetailRow>
              {record.cache_read_input_tokens > 0 && (
                <DetailRow label="Cache read tokens">
                  <Mono>{fmtNum(record.cache_read_input_tokens)}</Mono>
                </DetailRow>
              )}
              {record.cache_creation_input_tokens > 0 && (
                <DetailRow label="Cache write tokens">
                  <Mono>{fmtNum(record.cache_creation_input_tokens)}</Mono>
                </DetailRow>
              )}
              <DetailRow label="Cache hit rate">
                <Mono>
                  {record.cache_read_input_tokens > 0
                    ? `${((record.cache_read_input_tokens / (record.prompt_tokens + record.cache_read_input_tokens)) * 100).toFixed(1)}%`
                    : '—'}
                </Mono>
              </DetailRow>
              <DetailRow label="Total tokens">
                <Mono strong>{fmtNum(record.total_tokens)}</Mono>
              </DetailRow>
            </DetailSection>

            <DetailSection title="Model">
              <CopyField
                label="Virtual model ID"
                value={record.virtual_model_id ?? record.model_id}
                mono
                wrap
              />
              {record.virtual_model_id && record.virtual_model_id !== record.model_id && (
                <CopyField label="Provider model ID" value={record.model_id} mono wrap />
              )}
              {record.provider && (
                <DetailRow label="Provider">
                  <Mono>{record.provider}</Mono>
                </DetailRow>
              )}
              {record.model_family && (
                <DetailRow label="Model family">
                  <Mono>{record.model_family}</Mono>
                </DetailRow>
              )}
              {record.routing_strategy && (
                <DetailRow label="Routing strategy">
                  <Mono>{record.routing_strategy}</Mono>
                </DetailRow>
              )}
              {record.retry_count > 0 && (
                <DetailRow label="Retries">
                  <Mono>{record.retry_count}</Mono>
                </DetailRow>
              )}
            </DetailSection>

            <DetailSection title="Identity">
              <CopyField label="Request ID" value={record.id} mono wrap />
              <CopyField label="Principal ID" value={record.principal_id} mono wrap />
              <DetailRow label="Principal type">
                <Mono>{record.principal_type}</Mono>
              </DetailRow>
              {record.token_id && (
                <CopyField label="API key ID" value={record.token_id} mono wrap />
              )}
              {keyName && <CopyField label="API key name" value={keyName} wrap />}
              <DetailRow label="API dialect">
                <Mono>{record.api_dialect}</Mono>
              </DetailRow>
            </DetailSection>
          </ModalBody>
        </>
      )}
    </Modal>
  );
}

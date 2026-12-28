'use client';

/** @tier 3 — logs-scoped. One request: what happened first, then what it was and who made it. */
import {
  Alert,
  FactList,
  Modal,
  ModalBody,
  ModalColumns,
  ModalHeader,
  Stack,
  Text,
} from '@keelgate/hades';
import type { Fact } from '@keelgate/hades';
import { useTimeZone } from '@keelgate/components';
import { fmtCost, fmtDate, fmtNum } from '@keelgate/utils';
import type { InferenceUsageRecord } from '../_types';
import { clockTime, durationWords, resultWords } from './log-words';

/** An identifier: in the mono face, with a button that copies it. */
const idFact = (label: string, id: string): Fact => ({ label, value: id, mono: true, copy: id });

const words = (value: string) => {
  const spaced = value.replace(/_/g, ' ');
  return spaced.charAt(0).toUpperCase() + spaced.slice(1);
};

function Group({ title, facts }: { title: string; facts: Fact[] }) {
  return (
    <Stack gap="snug">
      <Text size="supporting" weight="strong">
        {title}
      </Text>
      <FactList facts={facts} />
    </Stack>
  );
}

/** What went wrong, before anything else a failed request has to say. */
function Failure({ record }: { record: InferenceUsageRecord }) {
  const detail = record.failure_details;
  const provider = [
    detail?.provider_http_status !== undefined ? `HTTP ${detail.provider_http_status}` : null,
    detail?.provider_error_type ?? null,
  ]
    .filter(Boolean)
    .join(', ');
  return (
    <Alert variant="error">
      <Stack gap="tight" minWidth="none">
        <Text size="supporting" weight="strong" mono={record.error_code !== null}>
          {record.error_code ?? resultWords(record.status)}
        </Text>
        <Text size="supporting" style={{ overflowWrap: 'anywhere' }}>
          {detail?.provider_error_message ?? 'No error message was recorded.'}
        </Text>
        {provider !== '' && (
          <Text size="caption" color="muted">
            {provider}
          </Text>
        )}
      </Stack>
    </Alert>
  );
}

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
    <Modal open={!!record} onClose={onClose} size="wide">
      {record && (
        <>
          <ModalHeader
            title={record.virtual_model_id ?? record.model_id}
            description={`${resultWords(record.status)}, ${fmtDate(record.created_at, timeZone)} at ${clockTime(record.created_at, timeZone)}`}
          />

          <ModalBody>
            <Stack gap="spacious">
              {record.status !== 'success' && <Failure record={record} />}

              <ModalColumns>
                <Stack gap="spacious">
                  <Group
                    title="Request"
                    facts={[
                      idFact('Request id', record.id),
                      { label: 'API format', value: record.api_dialect },
                      { label: 'Retries', value: fmtNum(record.retry_count) },
                      { label: 'Latency', value: durationWords(record.latency_ms) },
                    ]}
                  />
                  <Group
                    title="Cost and tokens"
                    facts={[
                      { label: 'Input', value: fmtNum(record.prompt_tokens) },
                      { label: 'Output', value: fmtNum(record.completion_tokens) },
                      { label: 'Cache read', value: fmtNum(record.cache_read_input_tokens) },
                      { label: 'Cache write', value: fmtNum(record.cache_creation_input_tokens) },
                      { label: 'Cost', value: fmtCost(record.estimated_cost_usd) },
                    ]}
                  />
                </Stack>
                <Group
                  title="Who and how"
                  facts={[
                    idFact('Caller', record.principal_id),
                    {
                      label: 'Caller type',
                      value:
                        record.principal_type === 'human' ? 'Person' : words(record.principal_type),
                    },
                    ...(record.agent_slug ? [{ label: 'Agent', value: record.agent_slug }] : []),
                    record.token_id
                      ? { label: 'Key', value: keyName ?? 'Unknown key', copy: record.token_id }
                      : { label: 'Key', value: 'None' },
                    { label: 'Provider', value: record.provider ?? 'None' },
                    idFact('Provider model', record.model_id),
                    {
                      label: 'Routing',
                      value: record.routing_strategy ? words(record.routing_strategy) : 'None',
                    },
                  ]}
                />
              </ModalColumns>
            </Stack>
          </ModalBody>
        </>
      )}
    </Modal>
  );
}

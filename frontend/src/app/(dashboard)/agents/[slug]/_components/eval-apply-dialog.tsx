'use client';

/**
 * @tier 3 · agents/[slug]-scoped. Saves the version that a comparison tried, the changed fields
 * only. A worse one needs a reason, and so does one that the agent's gate holds back.
 */

import { useState } from 'react';
import {
  Alert,
  Button,
  List,
  ListItem,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Stack,
  Text,
} from '@keelgate/hades';
import type { EvalsResponse, EvalTrial, TrialVerdict } from '@keelgate/shared/api';
import { changeWords } from '../../_lib/config-changes';
import { editOf, needsReason } from '../../_lib/eval-words';
import { UNTRIED, evalFailure, saveVersion } from '../_services/evals-api';
import { UntriedReason } from './untried-version';

export function EvalApplyDialog({
  agentTypeId,
  trial,
  evals,
  onClose,
  onApplied,
}: {
  agentTypeId: string;
  trial: EvalTrial;
  evals: EvalsResponse;
  onClose: () => void;
  /** The agent has changed. */
  onApplied: () => void;
}) {
  const [asks, setAsks] = useState(() => needsReason(trial.verdict, evals.gate));
  const [verdict, setVerdict] = useState<TrialVerdict>(trial.verdict);
  const [reason, setReason] = useState('');
  const [failure, setFailure] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function apply() {
    setBusy(true);
    setFailure(null);
    const res = await saveVersion(agentTypeId, {
      ...editOf(evals.now, trial.after),
      ...(asks && { untried_reason: reason.trim() }),
    });
    setBusy(false);
    if (res.ok) return onApplied();
    if (res.code === UNTRIED && !asks) {
      setVerdict((res.details.verdict as TrialVerdict | undefined) ?? '');
      return setAsks(true);
    }
    setFailure(evalFailure(res));
  }

  return (
    <Modal open onClose={busy ? () => undefined : onClose} size="md">
      <ModalHeader title="Use the new version?" />
      <ModalBody>
        <Stack gap="comfortable">
          <Stack gap="snug">
            <Text size="supporting">New runs of the agent start with it.</Text>
            <List gap="tight">
              {trial.changes.map((change) => (
                <ListItem key={change.field}>
                  <Text size="supporting" color="muted" style={{ overflowWrap: 'anywhere' }}>
                    {changeWords(change)}
                  </Text>
                </ListItem>
              ))}
            </List>
          </Stack>
          {asks && <UntriedReason verdict={verdict} value={reason} onChange={setReason} />}
          {failure && <Alert variant="error">{failure}</Alert>}
        </Stack>
      </ModalBody>
      <ModalFooter>
        <Button variant="outline" size="sm" onClick={onClose} disabled={busy}>
          Cancel
        </Button>
        <Button
          size="sm"
          variant={asks ? 'warning' : 'default'}
          disabled={busy || (asks && !reason.trim())}
          onClick={() => void apply()}
        >
          {busy ? 'Saving…' : asks ? 'Use it all the same' : 'Use the new version'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

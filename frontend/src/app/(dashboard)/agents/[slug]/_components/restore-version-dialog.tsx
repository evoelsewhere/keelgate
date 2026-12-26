'use client';

/**
 * @tier 3 · agents/[slug]-scoped. Asks before the agent takes on an earlier version, then says what
 * came back and what is still different.
 */

import { useState } from 'react';
import {
  Alert,
  Button,
  Callout,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Stack,
  Text,
} from '@keelgate/hades';
import { declarativeRefusal } from '@keelgate/lib/declarative';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { writeRequest } from '@keelgate/lib/write-request';
import type { RestoredConfiguration } from '@keelgate/shared/api';
import { fieldList } from '../../_lib/config-changes';
import { UNTRIED } from '../_services/evals-api';

const capital = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);

function Result({ result }: { result: RestoredConfiguration }) {
  return (
    <Stack gap="comfortable" role="status">
      <Text size="supporting">
        {result.restored.length
          ? `${capital(fieldList(result.restored))} brought back. New runs start with this version.`
          : 'Nothing changed: the agent has the instructions, model, effort and harness of this version already.'}
      </Text>
      {result.not_restored.length > 0 && (
        <Callout variant="warning">
          <Stack gap="tight">
            <Text size="supporting">
              Still different from that version: {fieldList(result.not_restored)}.
            </Text>
            <Text size="caption" color="muted">
              These were not brought back. Change them under Configure if this version needs them.
            </Text>
          </Stack>
        </Callout>
      )}
    </Stack>
  );
}

export function RestoreVersionDialog({
  agentTypeId,
  digest,
  used,
  onClose,
  onCompare,
  onRestored,
}: {
  agentTypeId: string;
  digest: string;
  /** When the version was used last, such as "Dec 3, 2026". */
  used: string;
  onClose: () => void;
  /** Opens the comparison that a held version needs first. */
  onCompare: () => void;
  /** The agent has changed. */
  onRestored: () => void;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // The agent's gate takes no version that no comparison tried, and a restore can give no reason.
  const [held, setHeld] = useState(false);
  const [result, setResult] = useState<RestoredConfiguration | null>(null);

  async function restore() {
    setBusy(true);
    setError(null);
    const res = await writeRequest<RestoredConfiguration>(
      'POST',
      ApiRoute.agentTypes.restoreConfiguration(agentTypeId, digest),
    );
    setBusy(false);
    if (!res.ok && res.code === UNTRIED) return setHeld(true);
    if (!res.ok) return setError(declarativeRefusal(res.code) ?? res.message);
    setResult(res.data);
    onRestored();
  }

  return (
    <Modal open onClose={busy ? () => undefined : onClose} size="md">
      <ModalHeader title={result ? 'Version in use' : 'Use this version again?'} />
      <ModalBody>
        {result ? (
          <Result result={result} />
        ) : (
          <Stack gap="comfortable">
            <Text size="supporting">
              The agent gets back the instructions, model, effort and harness of the version last
              used on {used}. New runs start with them.
            </Text>
            <Text size="supporting" color="muted">
              Its rights, connections, skills and environments stay as they are now.
            </Text>
            {held && (
              <Alert variant="warning">
                <Text size="supporting">
                  This agent takes no version before a comparison found no broken case in it.
                </Text>
              </Alert>
            )}
            {error && <Alert variant="error">{error}</Alert>}
          </Stack>
        )}
      </ModalBody>
      <ModalFooter>
        {result ? (
          <Button size="sm" onClick={onClose}>
            Done
          </Button>
        ) : (
          <>
            <Button variant="outline" size="sm" onClick={onClose} disabled={busy}>
              Cancel
            </Button>
            {held ? (
              <Button size="sm" onClick={onCompare}>
                Compare with this version
              </Button>
            ) : (
              <Button size="sm" onClick={() => void restore()} disabled={busy}>
                {busy ? 'Working…' : 'Use this version'}
              </Button>
            )}
          </>
        )}
      </ModalFooter>
    </Modal>
  );
}

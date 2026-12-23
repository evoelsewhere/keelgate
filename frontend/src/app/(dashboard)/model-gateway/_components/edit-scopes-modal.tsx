'use client';

import { useCallback, useEffect, useState } from 'react';
import {
  Alert,
  Button,
  Form,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Text,
} from '@keelgate/hades';
import type { UpdatePATScopesResult } from '../_services/tokens-server';
import { ScopePicker, useIsDesktop } from '@keelgate/components';
import type { ScopeOption } from '@keelgate/components';
import type { PAT } from '@keelgate/shared/api';

interface EditScopesModalProps {
  pat: PAT | null;
  availableScopes: string[];
  scopeOptions?: ScopeOption[];
  onClose: () => void;
  onUpdated: () => void;
  /** Saves the permissions; the page passes the server action, a story a stand-in. */
  update: (id: string, scopes: string[]) => Promise<UpdatePATScopesResult>;
}

const FORM_ID = 'edit-scopes-form';

export function EditScopesModal({
  pat,
  availableScopes,
  scopeOptions,
  onClose,
  onUpdated,
  update,
}: EditScopesModalProps) {
  const isDesktop = useIsDesktop();
  const buttonSize = isDesktop ? 'sm' : 'lg';
  const [selectedScopes, setSelectedScopes] = useState<string[]>([]);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Initialise / reset state whenever the target PAT changes.
  useEffect(() => {
    if (!pat) {
      setSelectedScopes([]);
      setError(null);
      return;
    }
    setSelectedScopes(pat.scopes ?? []);
    setError(null);
  }, [pat]);

  const handleSubmit = useCallback(
    async (e: React.FormEvent) => {
      e.preventDefault();
      if (!pat) return;
      setError(null);

      if (selectedScopes.length === 0) {
        setError('Choose at least one permission.');
        return;
      }

      setSubmitting(true);
      try {
        const result = await update(pat.id, selectedScopes);
        if (!result.ok) {
          // A 503 can leave the key with its grant replaced by nothing.
          setError(
            result.status === 503
              ? 'The permissions were not saved. The key may have no permissions until you try again.'
              : result.message,
          );
          return;
        }
        onUpdated();
        onClose();
      } catch {
        setError('Something went wrong. Please try again.');
      } finally {
        setSubmitting(false);
      }
    },
    [pat, selectedScopes, onUpdated, onClose, update],
  );

  return (
    <Modal open={!!pat} onClose={onClose} size="lg">
      <ModalHeader
        title="Edit permissions"
        description={pat ? `${pat.name} can do no more than you can.` : undefined}
      />
      {/* The form lives inside ModalBody, not around it, so ModalBody and ModalFooter
          stay direct children of the Modal panel: that is what lets the body shrink
          and scroll while the footer stays in view. The submit button reaches the
          form through its `form` attribute. */}
      <ModalBody constrained>
        <Form id={FORM_ID} onSubmit={(e) => void handleSubmit(e)} noValidate gap="comfortable">
          {availableScopes.length === 0 ? (
            <Text size="supporting" color="muted">
              Your account has no permissions to give to a key.
            </Text>
          ) : (
            <ScopePicker
              options={scopeOptions}
              scopes={availableScopes}
              selected={selectedScopes}
              onChange={setSelectedScopes}
              noun="permission"
            />
          )}

          {error && (
            <Alert variant="error">
              <Text size="supporting">{error}</Text>
            </Alert>
          )}
        </Form>
      </ModalBody>

      <ModalFooter>
        <Button
          type="button"
          variant="ghost"
          size={buttonSize}
          onClick={onClose}
          disabled={submitting}
        >
          Cancel
        </Button>
        <Button
          type="submit"
          form={FORM_ID}
          variant="default"
          size={buttonSize}
          disabled={submitting}
        >
          {submitting ? 'Saving…' : 'Save permissions'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

'use client';

import { useEffect, useState } from 'react';
import {
  Alert,
  Button,
  Form,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Stack,
  Text,
} from '@keelgate/hades';
import type { UpdatePATScopesResult } from '../_services/tokens-server';
import { ScopePicker, useIsDesktop } from '@keelgate/components';
import type { ScopeOption } from '@keelgate/components';
import { hasScopeCovering } from '@keelgate/lib/permissions';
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

  const unlisted = (pat?.scopes ?? []).filter((scope) => !availableScopes.includes(scope));
  // A key may hold a part of what its owner has, such as one model of a provider.
  const narrower = unlisted.filter((scope) => hasScopeCovering(availableScopes, scope));
  // The API refuses a permission that the owner has lost, and every other change with it. An empty
  // list may also be one that did not load, which says nothing about the key.
  const lost =
    availableScopes.length === 0 ? [] : unlisted.filter((scope) => !narrower.includes(scope));
  const chosen = selectedScopes.filter((scope) => !lost.includes(scope));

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

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!pat) return;
    setError(null);

    if (chosen.length === 0) {
      setError('Choose at least one permission.');
      return;
    }

    setSubmitting(true);
    try {
      const result = await update(pat.id, chosen);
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
  };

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
          {lost.length > 0 && (
            <Alert variant="warning">
              <Stack gap="tight" minWidth="none">
                <Text size="supporting">
                  {lost.length === 1
                    ? 'You no longer have this permission of the key. Saving takes it from the key.'
                    : 'You no longer have these permissions of the key. Saving takes them from the key.'}
                </Text>
                {lost.map((scope) => (
                  <Text key={scope} size="caption" mono style={{ overflowWrap: 'anywhere' }}>
                    {scope}
                  </Text>
                ))}
              </Stack>
            </Alert>
          )}
          {availableScopes.length === 0 ? (
            <Text size="supporting" color="muted">
              Your account has no permissions to give to a key.
            </Text>
          ) : (
            <ScopePicker
              options={
                scopeOptions?.length && narrower.length > 0
                  ? [...scopeOptions, ...narrower.map((scope) => ({ scope }))]
                  : scopeOptions
              }
              scopes={narrower.length > 0 ? [...availableScopes, ...narrower] : availableScopes}
              selected={chosen}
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

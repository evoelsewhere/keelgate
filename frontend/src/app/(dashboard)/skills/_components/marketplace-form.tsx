'use client';

/** @tier 3 — skills-scoped. Adds a console Marketplace, or changes one. */

import { useEffect, useState } from 'react';
import {
  Alert,
  Button,
  FormField,
  Input,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  NativeSelect,
  Stack,
} from '@keelgate/hades';
import type {
  CreateMarketplaceRequest,
  Integration,
  Marketplace,
  MarketplaceOrigin,
  UpdateMarketplaceRequest,
} from '@keelgate/shared/api';
import {
  createMarketplace,
  fetchGitHubIntegrations,
  updateMarketplace,
  type FetchResult,
} from '../_services/skills-api';
import { isBundleSlug, slugText } from '../_types';

interface MarketplaceFormProps {
  /** The Marketplace to change; left out to add one. */
  editing?: Marketplace;
  onClose: () => void;
  onSaved: () => void;
}

function draftOf(m?: Marketplace): CreateMarketplaceRequest {
  const [owner = '', repo = ''] = m?.repository.split('/') ?? [];
  return {
    slug: m?.slug ?? '',
    origin: m?.origin ?? 'internal',
    owner,
    repo,
    ref: m?.ref ?? '',
    integration: m?.integration ?? '',
  };
}

/** The fields that differ, so a save does not undo a change the form never saw. */
function changes(
  from: CreateMarketplaceRequest,
  to: CreateMarketplaceRequest,
): UpdateMarketplaceRequest {
  const keys = ['origin', 'owner', 'repo', 'ref', 'integration'] as const;
  return Object.fromEntries(keys.filter((k) => from[k] !== to[k]).map((k) => [k, to[k]]));
}

export function MarketplaceForm({ editing, onClose, onSaved }: MarketplaceFormProps) {
  const [initial] = useState(() => draftOf(editing));
  const [draft, setDraft] = useState(initial);
  const [integrations, setIntegrations] = useState<FetchResult<Integration[]> | null>(null);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    void fetchGitHubIntegrations(controller.signal).then((result) => {
      if (controller.signal.aborted) return;
      setIntegrations(result);
      // The only integration needs no choosing.
      if (result.data?.length === 1) {
        const [only] = result.data;
        setDraft((d) => (d.integration ? d : { ...d, integration: only.name }));
      }
    });
    return () => controller.abort();
  }, []);

  const set = (field: keyof CreateMarketplaceRequest, value: string) =>
    setDraft((d) => ({ ...d, [field]: value }));

  const options = integrations?.data ?? [];
  const slugError =
    draft.slug && !isBundleSlug(draft.slug)
      ? 'Use lowercase letters, digits and hyphens, with no hyphen at either end.'
      : draft.slug === 'bundles'
        ? 'The slug "bundles" is reserved.'
        : undefined;
  const complete =
    !!draft.slug &&
    !slugError &&
    !!draft.owner.trim() &&
    !!draft.repo.trim() &&
    !!draft.integration;

  const submit = async () => {
    setPending(true);
    setError(null);
    const next = {
      ...draft,
      owner: draft.owner.trim(),
      repo: draft.repo.trim(),
      ref: draft.ref.trim(),
    };
    const result = editing
      ? await updateMarketplace(editing.slug, changes(initial, next))
      : await createMarketplace(next);
    setPending(false);
    if (result.error) setError(result.error.message);
    else onSaved();
  };

  return (
    <Modal open onClose={pending ? () => {} : onClose} size="md">
      <ModalHeader
        title={editing ? 'Edit marketplace' : 'Add marketplace'}
        description="A GitHub repository that offers skills."
      />
      <ModalBody>
        <Stack gap="comfortable">
          {error && <Alert variant="error">{error}</Alert>}
          {integrations?.error && (
            <Alert variant="error">
              Could not load the GitHub integrations: {integrations.error.message}
            </Alert>
          )}
          {integrations?.data?.length === 0 && (
            <Alert variant="warning">
              This tenant has no GitHub integration. Ask an administrator to set one up, then add
              the marketplace.
            </Alert>
          )}
          <FormField
            label="Slug"
            id="marketplace-slug"
            hint={editing ? 'The slug cannot change.' : 'Names the marketplace in addresses.'}
            error={slugError}
            required
          >
            <Input
              id="marketplace-slug"
              value={draft.slug}
              disabled={!!editing}
              onChange={(e) => set('slug', slugText(e.target.value))}
            />
          </FormField>
          <FormField label="Origin" id="marketplace-origin" required>
            <NativeSelect
              id="marketplace-origin"
              value={draft.origin}
              onChange={(e) => set('origin', e.target.value as MarketplaceOrigin)}
            >
              <option value="internal">Internal</option>
              <option value="external">External</option>
            </NativeSelect>
          </FormField>
          <FormField label="GitHub owner" id="marketplace-owner" required>
            <Input
              id="marketplace-owner"
              value={draft.owner}
              onChange={(e) => set('owner', e.target.value)}
            />
          </FormField>
          <FormField label="Repository" id="marketplace-repo" required>
            <Input
              id="marketplace-repo"
              value={draft.repo}
              onChange={(e) => set('repo', e.target.value)}
            />
          </FormField>
          <FormField
            label="Ref"
            id="marketplace-ref"
            hint="A branch or commit SHA. Leave empty for the default branch."
          >
            <Input
              id="marketplace-ref"
              value={draft.ref}
              onChange={(e) => set('ref', e.target.value)}
            />
          </FormField>
          <FormField
            label="GitHub integration"
            id="marketplace-integration"
            hint="The marketplace reads the repository with this integration's GitHub App."
            required
          >
            <NativeSelect
              id="marketplace-integration"
              value={draft.integration}
              onChange={(e) => set('integration', e.target.value)}
            >
              <option value="">{integrations ? 'Choose…' : 'Loading…'}</option>
              {options.map((i) => (
                <option key={i.name} value={i.name}>
                  {i.display_name ? `${i.name} (${i.display_name})` : i.name}
                </option>
              ))}
            </NativeSelect>
          </FormField>
        </Stack>
      </ModalBody>
      <ModalFooter>
        <Button variant="outline" size="sm" onClick={onClose} disabled={pending}>
          Cancel
        </Button>
        <Button size="sm" onClick={() => void submit()} disabled={pending || !complete}>
          {pending ? 'Saving…' : editing ? 'Save' : 'Add marketplace'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

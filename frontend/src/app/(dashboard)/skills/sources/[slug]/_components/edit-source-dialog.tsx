'use client';

/** @tier 3 — skills/sources-scoped. A stored source's name, origin, ref and whether it follows. */

import { useId, useState } from 'react';
import {
  Alert,
  Button,
  Form,
  FormField,
  Input,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  SegmentedControl,
  Stack,
  Text,
  ToggleRow,
} from '@keelgate/hades';
import type { MarketplaceOrigin, SkillSourceDetail } from '@keelgate/shared/api';
import { updateSource } from '../../../_services/sources-api';

interface Props {
  source: SkillSourceDetail;
  onClose: () => void;
  onSaved: (source: SkillSourceDetail) => void;
  /** Someone else changed it, so it is read again. */
  onStale: () => void;
}

export function EditSourceDialog({ source, onClose, onSaved, onStale }: Props) {
  const formId = useId();
  const upload = source.kind === 'upload';
  const [name, setName] = useState(source.name);
  const [origin, setOrigin] = useState<MarketplaceOrigin>(source.origin);
  const [ref, setRef] = useState(source.ref ?? '');
  const [follow, setFollow] = useState(source.follow);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // Only a source of the organization can follow its branch.
  const following = origin === 'internal' && follow;

  async function save() {
    if (saving || !name.trim()) return;
    setSaving(true);
    setError(null);
    const res = await updateSource(source.slug, {
      version: source.version!,
      ...(name.trim() !== source.name && { name: name.trim() }),
      ...(origin !== source.origin && { origin }),
      ...(!upload && ref.trim() !== (source.ref ?? '') && { ref: ref.trim() }),
      ...(!upload && following !== source.follow && { follow: following }),
    });
    if (res.error) {
      setSaving(false);
      setError(res.error.message);
      if (res.error.status === 409) onStale();
      return;
    }
    onSaved(res.data);
  }

  return (
    <Modal open onClose={onClose} dismissOnOutsideClick={false}>
      <ModalHeader title="Edit source" />
      <ModalBody>
        <Form
          id={formId}
          aria-label="Source"
          gap="comfortable"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            void save();
          }}
        >
          <FormField label="Name" {...(!name.trim() && { error: 'Enter a name.' })}>
            <Input value={name} onChange={(e) => setName(e.target.value)} />
          </FormField>
          {!upload && (
            <>
              <Stack gap="snug" align="start">
                <Text size="supporting" weight="emphasis">
                  Who writes these skills
                </Text>
                <SegmentedControl
                  aria-label="Who writes these skills"
                  value={origin}
                  onChange={(v) => setOrigin(v as MarketplaceOrigin)}
                  options={[
                    { value: 'external', label: 'Someone else' },
                    { value: 'internal', label: 'My organization' },
                  ]}
                />
              </Stack>
              <FormField label="Branch or tag" hint="A new one shows as an update to accept.">
                <Input mono value={ref} onChange={(e) => setRef(e.target.value)} />
              </FormField>
              {origin === 'internal' && (
                <ToggleRow
                  label="Follow the branch"
                  description="New commits are accepted without a person."
                  checked={follow}
                  onChange={setFollow}
                />
              )}
            </>
          )}
          {error && (
            <Alert variant="error">
              <Text size="supporting">{error}</Text>
            </Alert>
          )}
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size="sm" onClick={onClose} disabled={saving}>
          Cancel
        </Button>
        <Button type="submit" form={formId} size="sm" disabled={saving || !name.trim()}>
          {saving ? 'Saving…' : 'Save'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

'use client';

/** @tier 3 — environments-scoped. Changes a console image. Saved credentials are never shown. */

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
import { useIsDesktop } from '@keelgate/components';
import type { SandboxImage } from '@keelgate/shared/api';
import { changeImage, imageFailure, readImages } from '../_services/images-api';
import { RegistryLoginFields } from './registry-login-fields';

type Login = 'keep' | 'replace' | 'remove';

export function ImageEditDialog({
  image,
  onClose,
  onSaved,
}: {
  image: SandboxImage;
  onClose: () => void;
  onSaved: () => void;
}) {
  const size = useIsDesktop() ? 'sm' : 'lg';
  const formId = useId();
  // The image the form was filled from; its version is what the change is made on.
  const [base, setBase] = useState(image);
  const [reference, setReference] = useState(image.image);
  const [description, setDescription] = useState(image.description);
  const [warm, setWarm] = useState(image.warm_requested ?? false);
  const [login, setLogin] = useState<Login>('keep');
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [stale, setStale] = useState(false);
  const [problem, setProblem] = useState<{ field: string; message: string } | null>(null);

  function fill(next: SandboxImage) {
    setBase(next);
    setReference(next.image);
    setDescription(next.description);
    setWarm(next.warm_requested ?? false);
    setLogin('keep');
    setUsername('');
    setPassword('');
    setStale(false);
    setProblem(null);
  }

  async function load() {
    setBusy(true);
    const res = await readImages();
    setBusy(false);
    if (!res.ok) return setProblem({ field: '', message: imageFailure(res) });
    const next = res.data.sandbox_images.find((i) => i.name === image.name);
    if (!next) return setProblem({ field: '', message: 'This image was deleted.' });
    fill(next);
  }

  async function save() {
    if (busy) return;
    setBusy(true);
    setProblem(null);
    const res = await changeImage(image.name, {
      version: base.version ?? 0,
      image: reference.trim(),
      description: description.trim(),
      warm,
      ...(login === 'replace' && { username, password }),
      ...(login === 'remove' && { username: '', password: '' }),
    });
    setBusy(false);
    if (res.ok) return onSaved();
    setStale(res.code === 'conflict');
    setProblem({
      field: typeof res.details.field === 'string' ? res.details.field : '',
      message: imageFailure(res),
    });
  }

  const loginShown = login === 'replace';
  const at = (field: string) => (problem?.field === field ? { error: problem.message } : {});
  const shownAtField =
    problem !== null &&
    (problem.field === 'image' ||
      problem.field === 'description' ||
      (loginShown && (problem.field === 'password' || problem.field === 'username')));

  return (
    <Modal open onClose={onClose} size="lg" dismissOnOutsideClick={false}>
      <ModalHeader title="Edit image" description={image.name} />
      <ModalBody>
        <Form
          id={formId}
          aria-label="Edit image"
          gap="comfortable"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            void save();
          }}
        >
          <FormField
            label="Image reference"
            hint="A changed reference is checked before it is saved."
            {...at('image')}
          >
            <Input mono value={reference} onChange={(e) => setReference(e.target.value)} />
          </FormField>
          <FormField label="Description" {...at('description')}>
            <Input value={description} onChange={(e) => setDescription(e.target.value)} />
          </FormField>
          <Stack gap="snug">
            <Text size="supporting" weight="emphasis">
              Registry sign-in
            </Text>
            <Text size="caption" color="muted">
              {base.has_credentials ? `Saved for ${base.registry_host}` : 'None saved'}
            </Text>
            <Stack direction="horizontal">
              <SegmentedControl
                aria-label="Registry sign-in"
                value={login}
                onChange={(value) => setLogin(value as Login)}
                options={
                  base.has_credentials
                    ? [
                        { value: 'keep', label: 'Keep' },
                        { value: 'replace', label: 'Replace' },
                        { value: 'remove', label: 'Remove' },
                      ]
                    : [
                        { value: 'keep', label: 'No sign-in' },
                        { value: 'replace', label: 'Add one' },
                      ]
                }
              />
            </Stack>
          </Stack>
          {loginShown && (
            <RegistryLoginFields
              username={username}
              password={password}
              onUsername={setUsername}
              onPassword={setPassword}
              {...at(problem?.field === 'username' ? 'username' : 'password')}
            />
          )}
          <ToggleRow
            label="Keep it on the host"
            description="It is downloaded now, so sandboxes start without waiting."
            checked={warm}
            onChange={setWarm}
          />
          {problem && !shownAtField && (
            <Alert variant="error">
              <Stack gap="snug" align="start">
                {problem.message}
                {stale && (
                  <Button variant="outline" size="sm" onClick={() => void load()} disabled={busy}>
                    Discard my changes and load it
                  </Button>
                )}
              </Stack>
            </Alert>
          )}
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size={size} onClick={onClose} disabled={busy}>
          Cancel
        </Button>
        <Button type="submit" form={formId} size={size} disabled={busy}>
          {busy ? 'Saving…' : 'Save changes'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

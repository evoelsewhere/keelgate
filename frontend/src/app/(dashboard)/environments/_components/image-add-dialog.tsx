'use client';

/**
 * @tier 3 — environments-scoped. Adds an image: the reference and its login are checked first, and
 * only an image that may run is asked for a name.
 */

import { useId, useState } from 'react';
import {
  Alert,
  Button,
  Callout,
  Form,
  FormField,
  Input,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Stack,
  Text,
  ToggleRow,
} from '@keelgate/hades';
import { useIsDesktop } from '@keelgate/components';
import { deriveSlug, slugInput } from '@keelgate/lib/slug';
import type { SandboxImageCheck } from '@keelgate/shared/api';
import { addImage, checkImage, imageFailure } from '../_services/images-api';
import { shortDigest } from '../_lib/image-words';
import { RegistryLoginFields } from './registry-login-fields';

/** The repository's last part, without a tag or digest. */
const suggestedName = (reference: string) =>
  deriveSlug(reference.split('@')[0]!.split('/').pop()!.split(':')[0]!);

interface Problem {
  field: string;
  message: string;
}

export function ImageAddDialog({ onClose, onAdded }: { onClose: () => void; onAdded: () => void }) {
  const size = useIsDesktop() ? 'sm' : 'lg';
  const formId = useId();
  const [reference, setReference] = useState('');
  const [signIn, setSignIn] = useState(false);
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [verdict, setVerdict] = useState<SandboxImageCheck | null>(null);
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [warm, setWarm] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<Problem | null>(null);

  const source = () => ({
    image: reference.trim(),
    ...(signIn && { username, password }),
  });

  /** A changed reference or login makes the verdict stale. */
  function edited<T>(set: (value: T) => void) {
    return (value: T) => {
      set(value);
      setVerdict(null);
      setProblem(null);
    };
  }

  async function submit() {
    if (busy) return;
    setBusy(true);
    setProblem(null);
    if (!verdict) {
      const res = await checkImage(source());
      setBusy(false);
      if (!res.ok) return setProblem(refused(res));
      setVerdict(res.data);
      if (!name) setName(suggestedName(res.data.image));
      return;
    }
    const res = await addImage({ ...source(), name, description: description.trim(), warm });
    setBusy(false);
    if (!res.ok) return setProblem(refused(res));
    onAdded();
  }

  const refused = (res: Parameters<typeof imageFailure>[0]): Problem => ({
    field: typeof res.details.field === 'string' ? res.details.field : '',
    message: imageFailure(res),
  });
  const at = (field: string) => (problem?.field === field ? { error: problem.message } : {});
  // What no visible field holds is said under the form.
  const shownAtField =
    problem !== null &&
    (problem.field === 'image' ||
      (signIn && (problem.field === 'password' || problem.field === 'username')) ||
      (verdict !== null && (problem.field === 'name' || problem.field === 'description')));

  return (
    <Modal open onClose={onClose} size="lg" dismissOnOutsideClick={false}>
      <ModalHeader title="Add image" description="An image built on the sandbox base image." />
      <ModalBody>
        <Form
          id={formId}
          aria-label="Add image"
          gap="comfortable"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            void submit();
          }}
        >
          <FormField label="Image reference" {...at('image')}>
            <Input
              mono
              value={reference}
              placeholder="registry.example.com/team/sandbox:1.0"
              onChange={(e) => edited(setReference)(e.target.value)}
            />
          </FormField>
          <ToggleRow
            label="The registry needs a sign-in"
            checked={signIn}
            onChange={edited(setSignIn)}
          />
          {signIn && (
            <RegistryLoginFields
              username={username}
              password={password}
              onUsername={edited(setUsername)}
              onPassword={edited(setPassword)}
              {...at(problem?.field === 'username' ? 'username' : 'password')}
            />
          )}
          {verdict && (
            <Stack gap="comfortable">
              <Callout variant="success">
                <Stack gap="tight" role="status">
                  <Text size="supporting" weight="emphasis">
                    This image can be used
                  </Text>
                  <Text size="caption" color="muted" mono title={verdict.digest}>
                    {shortDigest(verdict.digest)}
                    {verdict.base_version && `, base ${verdict.base_version}`}
                  </Text>
                </Stack>
              </Callout>
              <FormField
                label="Name"
                hint="Environments name the image by it. It cannot be changed later."
                {...at('name')}
              >
                <Input mono value={name} onChange={(e) => setName(slugInput(e.target.value))} />
              </FormField>
              <FormField label="Description" hint="The tools it has." {...at('description')}>
                <Input value={description} onChange={(e) => setDescription(e.target.value)} />
              </FormField>
              <ToggleRow
                label="Keep it on the host"
                description="It is downloaded now, so sandboxes start without waiting."
                checked={warm}
                onChange={setWarm}
              />
            </Stack>
          )}
          {problem && !shownAtField && <Alert variant="error">{problem.message}</Alert>}
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size={size} onClick={onClose} disabled={busy}>
          Cancel
        </Button>
        <Button type="submit" form={formId} size={size} disabled={busy || !reference.trim()}>
          {verdict ? (busy ? 'Adding…' : 'Add image') : busy ? 'Checking…' : 'Check'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

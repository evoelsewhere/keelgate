'use client';

/**
 * @tier 3 — environments-scoped. Adds or changes a service of the team's own. The image can be
 * checked against its registry before anything is saved.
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
  SectionLabel,
  SegmentedControl,
  Stack,
  Text,
  Textarea,
  ToggleRow,
} from '@keelgate/hades';
import { useIsDesktop } from '@keelgate/components';
import { slugInput } from '@keelgate/lib/slug';
import type { TeamService, TeamServiceCheck } from '@keelgate/shared/api';
import { addService, changeService, checkService, serviceFailure } from '../_services/services-api';
import { shortDigest } from '../_lib/image-words';
import { EMPTY_SERVICE, serviceForm, serviceSpec, type ServiceForm } from '../_lib/service-form';
import { RegistryLoginFields } from './registry-login-fields';

type Login = 'keep' | 'replace' | 'remove';

interface Problem {
  field: string;
  message: string;
}

const USAGE_LIMIT = 300;

/** The fields that show a refusal of their own; anything else is said under the form. */
const SHOWN = [
  'name',
  'image',
  'description',
  'usage',
  'port',
  'also_ports',
  'user',
  'memory',
  'start_seconds',
  'command',
  'env',
  'variables',
  'volumes',
  'tmpfs',
  'password',
];

export function ServiceDialog({
  service,
  onClose,
  onSaved,
}: {
  /** The service to change; none adds one. */
  service?: TeamService;
  onClose: () => void;
  onSaved: () => void;
}) {
  const size = useIsDesktop() ? 'sm' : 'lg';
  const formId = useId();
  const [name, setName] = useState(service?.name ?? '');
  const [form, setForm] = useState<ServiceForm>(service ? serviceForm(service) : EMPTY_SERVICE);
  const [login, setLogin] = useState<Login>('keep');
  const [signIn, setSignIn] = useState(false);
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [verdict, setVerdict] = useState<TeamServiceCheck | null>(null);
  const [busy, setBusy] = useState<'check' | 'save' | null>(null);
  const [problem, setProblem] = useState<Problem | null>(null);

  const enters = service?.has_credentials ? login === 'replace' : signIn;
  const credentials = () => {
    if (enters) return { username, password };
    return login === 'remove' ? { username: '', password: '' } : {};
  };

  const set = (key: keyof ServiceForm) => (value: string) => {
    setForm((now) => ({ ...now, [key]: value }));
    setProblem(null);
    if (key === 'image') setVerdict(null);
  };
  const refused = (res: Parameters<typeof serviceFailure>[0]): Problem => ({
    field: typeof res.details.field === 'string' ? res.details.field : '',
    message: serviceFailure(res),
  });
  const at = (field: string) => (problem?.field === field ? { error: problem.message } : {});

  async function check() {
    setBusy('check');
    setProblem(null);
    setVerdict(null);
    const res = await checkService({ image: form.image.trim(), ...credentials() });
    setBusy(null);
    if (!res.ok) return setProblem(refused(res));
    setVerdict(res.data);
  }

  async function submit() {
    if (busy) return;
    setBusy('save');
    setProblem(null);
    const body = { ...serviceSpec(form), ...credentials() };
    const res = service
      ? await changeService(service.name, { ...body, version: service.version })
      : await addService({ ...body, name });
    setBusy(null);
    if (!res.ok) return setProblem(refused(res));
    onSaved();
  }

  const text = (
    key: keyof ServiceForm,
    field: string,
    label: string,
    props: { hint?: string; placeholder?: string; mono?: boolean } = {},
  ) => (
    <FormField label={label} {...(props.hint && { hint: props.hint })} {...at(field)}>
      <Input
        mono={props.mono ?? true}
        value={form[key]}
        {...(props.placeholder && { placeholder: props.placeholder })}
        onChange={(e) => set(key)(e.target.value)}
      />
    </FormField>
  );
  const area = (key: keyof ServiceForm, field: string, label: string, hint: string) => (
    <FormField label={label} hint={hint} {...at(field)}>
      <Textarea mono rows={2} value={form[key]} onChange={(e) => set(key)(e.target.value)} />
    </FormField>
  );

  const title = service ? `Edit ${service.name}` : 'Add service';
  return (
    <Modal open onClose={onClose} size="lg" dismissOnOutsideClick={false}>
      <ModalHeader
        title={title}
        description="A server that runs beside each sandbox whose environment names it."
      />
      <ModalBody>
        <Form
          id={formId}
          aria-label={title}
          gap="comfortable"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            void submit();
          }}
        >
          <Callout variant="info">
            <Text size="supporting">
              The service must listen on 127.0.0.1 only. If it also answers on the sandbox&apos;s
              network address, other containers could reach it, so it is stopped: the sandbox starts
              without it and the agent is told why.
            </Text>
          </Callout>

          {!service && (
            <FormField
              label="Name"
              hint={`Environments name it custom/${name || '<name>'}. It cannot be changed later.`}
              {...at('name')}
            >
              <Input mono value={name} onChange={(e) => setName(slugInput(e.target.value))} />
            </FormField>
          )}
          {text('image', 'image', 'Image reference', {
            hint: 'With a version tag or a digest. It is pinned to the digest it points at now.',
            placeholder: 'registry.example.com/team/search:2.1',
          })}
          {service?.has_credentials ? (
            <Stack gap="cozy">
              <Text size="supporting" weight="emphasis">
                Registry sign-in
              </Text>
              <SegmentedControl
                aria-label="Registry sign-in"
                value={login}
                onChange={(value) => setLogin(value as Login)}
                options={[
                  { value: 'keep', label: 'Keep saved' },
                  { value: 'replace', label: 'Replace' },
                  { value: 'remove', label: 'Remove' },
                ]}
              />
            </Stack>
          ) : (
            <ToggleRow label="The registry needs a sign-in" checked={signIn} onChange={setSignIn} />
          )}
          {enters && (
            <RegistryLoginFields
              username={username}
              password={password}
              onUsername={setUsername}
              onPassword={setPassword}
              {...at('password')}
            />
          )}
          <Stack direction="horizontal" align="center" gap="snug" wrap>
            <Button
              type="button"
              variant="outline"
              size={size}
              disabled={busy !== null || !form.image.trim()}
              onClick={() => void check()}
            >
              {busy === 'check' ? 'Checking…' : 'Check'}
            </Button>
            <Stack role="status" minWidth="none">
              {verdict && (
                <Text size="caption" color="muted">
                  The image can be read: {shortDigest(verdict.digest)}
                  {verdict.user ? `, built to run as ${verdict.user}` : ''}
                </Text>
              )}
            </Stack>
          </Stack>

          {text('description', 'description', 'Description', {
            hint: 'What environment authors are told about it.',
            mono: false,
          })}
          <FormField
            label="How an agent uses it"
            hint={`${[...form.usage].length} of ${USAGE_LIMIT} characters. Say its address, the variable to read and what an agent gets wrong without it.`}
            {...at('usage')}
          >
            <Textarea rows={3} value={form.usage} onChange={(e) => set('usage')(e.target.value)} />
          </FormField>

          <Stack direction={{ base: 'vertical', sm: 'horizontal' }} gap="cozy">
            {text('port', 'port', 'Port', { placeholder: '8080' })}
            {text('alsoPorts', 'also_ports', 'Other ports', { placeholder: '8081, 8082' })}
          </Stack>
          <Stack direction={{ base: 'vertical', sm: 'horizontal' }} gap="cozy">
            {text('user', 'user', 'User (uid:gid)', { hint: 'Never root.' })}
            {text('memory', 'memory', 'Memory', { placeholder: '512Mi' })}
            {text('startSeconds', 'start_seconds', 'Start time (seconds)')}
          </Stack>

          <SectionLabel>Container</SectionLabel>
          {area('command', 'command', 'Command', "One argument a line. Empty keeps the image's.")}
          {area(
            'env',
            'env',
            'Variables of the service',
            'NAME=value a line. No secrets: {{password}} is a password made up for each sandbox.',
          )}
          {area(
            'variables',
            'variables',
            'Variables given to the sandbox',
            'Such as SEARCH_URL=http://localhost:8080.',
          )}
          {area('volumes', 'volumes', 'Writable folders', 'One a line. Removed with the sandbox.')}
          {area('tmpfs', 'tmpfs', 'Temporary folders', 'One a line. Held in memory.')}

          {problem && !SHOWN.includes(problem.field) && (
            <Alert variant="error">{problem.message}</Alert>
          )}
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size={size} onClick={onClose} disabled={busy !== null}>
          Cancel
        </Button>
        <Button type="submit" form={formId} size={size} disabled={busy !== null}>
          {busy === 'save' ? 'Saving…' : service ? 'Save' : 'Add service'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

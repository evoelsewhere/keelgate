'use client';

/**
 * @tier 3 — integrations-scoped. Connects a provider with a form: a name first, which reserves
 * the webhook address, then the steps in the other system and the values to bring back.
 * A credential typed here lives in this form only, until the provider check passes and it is saved.
 */

import { useId, useState } from 'react';
import { useRouter } from 'next/navigation';
import {
  Alert,
  Anchor,
  Button,
  CopyField,
  Form,
  FormField,
  Input,
  Modal,
  ModalBody,
  ModalColumns,
  ModalFooter,
  ModalHeader,
  Stack,
  Text,
  ToggleRow,
} from '@keelgate/hades';
import { MoreSettings, PROVIDER_LABEL, useIsDesktop } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { useBrand } from '@keelgate/theme/brand-provider';
import type {
  FormProvider,
  IntegrationSetup,
  ProviderSetup,
  ProviderSetupForm,
} from '@keelgate/shared/api';
import { PROVIDER_GUIDES, refusalWords, type SetupStep } from '../_providers';
import {
  finishProviderSetup,
  startProviderSetup,
  type Refusal,
} from '../_services/integrations-api';
import { integrationNameProblem } from '../_utils/github';

interface ConnectProviderDialogProps {
  provider: FormProvider;
  /** An unfinished setup to continue. */
  setup?: IntegrationSetup;
  onClose: () => void;
}

/** A listed setup of a form carries the values to copy. */
const hasValues = (setup: IntegrationSetup): setup is ProviderSetup =>
  Boolean(setup.webhook_url && setup.callback_url);

export function ConnectProviderDialog({ provider, setup, onClose }: ConnectProviderDialogProps) {
  const [started, setStarted] = useState(setup && hasValues(setup) ? setup : null);
  return (
    <Modal open onClose={onClose} size={started ? 'wide' : 'lg'} dismissOnOutsideClick={false}>
      <ModalHeader
        title={`Connect ${PROVIDER_LABEL[provider]}`}
        {...(started && { description: started.name })}
      />
      {started ? (
        <ValuesForm provider={provider} setup={started} onClose={onClose} />
      ) : (
        <NameForm provider={provider} onStarted={setStarted} onClose={onClose} />
      )}
    </Modal>
  );
}

function NameForm({
  provider,
  onStarted,
  onClose,
}: {
  provider: FormProvider;
  onStarted: (setup: ProviderSetup) => void;
  onClose: () => void;
}) {
  const size = useIsDesktop() ? 'sm' : 'lg';
  const { productName } = useBrand();
  const formId = useId();
  const [name, setName] = useState<string>(provider);
  const [submitted, setSubmitted] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<{ taken: boolean; message: string } | null>(null);
  const problem = submitted ? integrationNameProblem(name) : null;
  const fieldError = problem ?? (error?.taken ? error.message : null);

  async function start() {
    setSubmitted(true);
    if (busy || integrationNameProblem(name)) return;
    setBusy(true);
    setError(null);
    const res = await startProviderSetup(provider, { name });
    if (res.ok) return onStarted(res.data);
    setBusy(false);
    setError({ taken: res.code === 'conflict', message: res.message });
  }

  return (
    <>
      <ModalBody flushY>
        <Form
          id={formId}
          aria-label={`Connect ${PROVIDER_LABEL[provider]}`}
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            void start();
          }}
        >
          <FormField
            label="Name"
            hint={`How ${productName} calls this integration. It cannot be changed later.`}
            {...(fieldError && { error: fieldError })}
          >
            <Input
              mono
              value={name}
              onChange={(e) => {
                setName(e.target.value);
                setError(null);
              }}
            />
          </FormField>
          {error && !error.taken && <Alert variant="error">{error.message}</Alert>}
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size={size} onClick={onClose} disabled={busy}>
          Cancel
        </Button>
        <Button type="submit" form={formId} size={size} disabled={busy}>
          {busy ? 'Starting…' : 'Continue'}
        </Button>
      </ModalFooter>
    </>
  );
}

/** Only Slack's own page is opened with the manifest. */
const isSlackPage = (address: string | undefined) =>
  Boolean(address?.startsWith('https://api.slack.com/'));

/** The steps as a plain list, each value beside the step where it is needed. */
function Steps({ steps, setup }: { steps: SetupStep[]; setup: ProviderSetup }) {
  return (
    <Stack gap="comfortable" role="list" aria-label="Steps">
      {steps.map((step) => (
        <Stack key={step.text} gap="tight" role="listitem" minWidth="none">
          <Text size="supporting" style={{ overflowWrap: 'anywhere' }}>
            {step.text}
          </Text>
          {step.copy && (
            <CopyField label={step.copy.label} value={setup[step.copy.value]} mono wrap />
          )}
          {step.createApp && isSlackPage(setup.create_url) && (
            <Text size="supporting">
              <Anchor href={setup.create_url} target="_blank" rel="noopener noreferrer">
                Create the app in Slack
              </Anchor>
            </Text>
          )}
          {step.link && (
            <Text size="supporting">
              <Anchor href={step.link.href} target="_blank" rel="noopener noreferrer">
                {step.link.label}
              </Anchor>
            </Text>
          )}
        </Stack>
      ))}
    </Stack>
  );
}

type FieldName =
  | 'group'
  | 'workspace'
  | 'site'
  | 'address'
  | 'token'
  | 'webhook_secret'
  | 'client_id'
  | 'client_secret';

/** The fields in the order they are drawn, so that the first refused one takes the focus. */
const ORDER: FieldName[] = [
  'group',
  'workspace',
  'site',
  'address',
  'token',
  'webhook_secret',
  'client_id',
  'client_secret',
];

function addressProblem(typed: string): string | null {
  if (!typed) return null;
  const url = URL.canParse(typed) ? new URL(typed) : null;
  return url?.protocol === 'https:' && url.pathname === '/' && !url.search && !url.username
    ? null
    : 'Enter an https address with no path, such as https://git.example.org.';
}

function ValuesForm({
  provider,
  setup,
  onClose,
}: {
  provider: FormProvider;
  setup: ProviderSetup;
  onClose: () => void;
}) {
  const router = useRouter();
  const size = useIsDesktop() ? 'sm' : 'lg';
  const { productName } = useBrand();
  const formId = useId();
  const guide = PROVIDER_GUIDES[provider];
  const label = PROVIDER_LABEL[provider];
  const [values, setValues] = useState<Partial<Record<FieldName | 'display_name', string>>>({});
  const [tools, setTools] = useState(true);
  const [feedback, setFeedback] = useState(true);
  const [submitted, setSubmitted] = useState(false);
  const [busy, setBusy] = useState(false);
  const [refusal, setRefusal] = useState<Refusal | null>(null);
  const [error, setError] = useState<string | null>(null);

  const typed = (name: FieldName | 'display_name') => (values[name] ?? '').trim();
  const account = guide.account;
  const signsIn = guide.clientSignsIn === true;
  const linking = !signsIn && (typed('client_id') !== '' || typed('client_secret') !== '');

  const problems: Partial<Record<FieldName, string | null>> = {
    ...(account && {
      [account.name]: account.read(typed(account.name)) === null ? account.problem : null,
    }),
    address: guide.selfHosted ? addressProblem(typed('address')) : null,
    token: /^[\x21-\x7e]+$/.test(typed('token')) ? null : `Paste the ${guide.token.label}.`,
    webhook_secret: guide.secret?.problem(typed('webhook_secret')) ?? null,
    client_id: signsIn
      ? /^[\x21-\x7e]+$/.test(typed('client_id'))
        ? null
        : `Paste the ${guide.client.id}.`
      : linking && !typed('client_id')
        ? `Enter the ${guide.client.id} too.`
        : null,
    client_secret:
      linking && !typed('client_secret') ? `Enter the ${guide.client.secret} too.` : null,
  };

  const errorOf = (name: FieldName) => {
    const message =
      (submitted ? problems[name] : null) ??
      (refusal?.field === name ? refusalWords(guide, refusal) : null);
    return message ? { error: message } : {};
  };
  const focus = (name: string) => document.getElementById(`${formId}-${name}`)?.focus();

  const field = (name: FieldName | 'display_name') => ({
    value: values[name] ?? '',
    autoComplete: 'off',
    spellCheck: false,
    onChange: (e: React.ChangeEvent<HTMLInputElement>) => {
      setValues((all) => ({ ...all, [name]: e.target.value }));
      if (refusal?.field === name) setRefusal(null);
      setError(null);
    },
  });

  async function connect() {
    setSubmitted(true);
    if (busy) return;
    const first = ORDER.find((name) => problems[name]);
    if (first) return focus(first);
    setBusy(true);
    setError(null);
    setRefusal(null);
    const body: ProviderSetupForm = {
      token: typed('token'),
      ...(guide.secret && { webhook_secret: typed('webhook_secret') }),
      ...(signsIn && { client_id: typed('client_id') }),
      tools,
      ...(typed('display_name') && { display_name: typed('display_name') }),
      ...(account && { [account.name]: account.read(typed(account.name)) }),
      ...(typed('address') && { address: typed('address') }),
      ...(linking && { client_id: typed('client_id'), client_secret: typed('client_secret') }),
      ...(guide.feedback && { feedback }),
    };
    const res = await finishProviderSetup(provider, setup.id, body);
    if (res.ok) {
      setValues({});
      onClose();
      return router.push(APP_ROUTES.integrations.detail(res.data.integration.name));
    }
    setBusy(false);
    const refused = res.refusal;
    if (refused && ORDER.some((name) => name === refused.field)) {
      setRefusal(refused);
      return focus(refused.field);
    }
    if (refused) return setError(refusalWords(guide, refused));
    setError(
      res.status === 404
        ? 'This setup has expired or was cancelled. Close this window and start again.'
        : res.message,
    );
  }

  const clientId = (
    <FormField id={`${formId}-client_id`} label={guide.client.id} {...errorOf('client_id')}>
      <Input mono {...field('client_id')} />
    </FormField>
  );

  return (
    <>
      <ModalBody flushY>
        <ModalColumns>
          <Steps steps={guide.steps} setup={setup} />
          <Form
            id={formId}
            aria-label={`Values from ${label}`}
            gap="comfortable"
            noValidate
            onSubmit={(e) => {
              e.preventDefault();
              void connect();
            }}
          >
            {account && (
              <FormField
                id={`${formId}-${account.name}`}
                label={account.label}
                hint={account.hint}
                {...errorOf(account.name)}
              >
                <Input mono {...field(account.name)} />
              </FormField>
            )}
            {guide.selfHosted && (
              <FormField
                id={`${formId}-address`}
                label={`Address of a self-hosted ${label}`}
                hint={`Leave empty for the hosted ${label}.`}
                {...errorOf('address')}
              >
                <Input mono inputMode="url" {...field('address')} />
              </FormField>
            )}
            {signsIn && clientId}
            <FormField
              id={`${formId}-token`}
              label={guide.token.label}
              hint={`${guide.token.hint} Stored encrypted and never shown again.`}
              {...errorOf('token')}
            >
              <Input type="password" mono {...field('token')} />
            </FormField>
            {guide.secret && (
              <FormField
                id={`${formId}-webhook_secret`}
                label={guide.secret.label}
                hint={guide.secret.hint}
                {...errorOf('webhook_secret')}
              >
                <Input type="password" mono {...field('webhook_secret')} />
              </FormField>
            )}

            {!signsIn && (
              <>
                <Stack gap="tight">
                  <Text size="supporting" weight="emphasis">
                    Account linking (optional)
                  </Text>
                  <Text size="supporting" color="muted">
                    People link their {label} account, so that runs they start count as theirs.
                    Leave both empty to skip it.
                  </Text>
                </Stack>
                {clientId}
                <FormField
                  id={`${formId}-client_secret`}
                  label={guide.client.secret}
                  {...errorOf('client_secret')}
                >
                  <Input type="password" mono {...field('client_secret')} />
                </FormField>
              </>
            )}

            <MoreSettings>
              <FormField label="Display name" hint={`Leave empty to use the name ${label} gives.`}>
                <Input maxLength={128} {...field('display_name')} />
              </FormField>
              <Stack gap="none">
                <ToggleRow
                  label={`${label} tools for agents`}
                  description={
                    guide.toolsNote ?? `Agents that are allowed to can use ${label} tools.`
                  }
                  checked={tools}
                  onChange={setTools}
                />
                {guide.feedback && (
                  <ToggleRow
                    label={`Write results back to ${label}`}
                    description="A run shows how it went on the message that started it."
                    checked={feedback}
                    onChange={setFeedback}
                  />
                )}
              </Stack>
            </MoreSettings>
            {error && <Alert variant="error">{error}</Alert>}
            <Text size="supporting" color="muted">
              {productName} tests these values with {label} before it saves them. If you close this
              window, the setup stays under Unfinished setups, and what you typed is not kept.
            </Text>
          </Form>
        </ModalColumns>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size={size} onClick={onClose} disabled={busy}>
          Close
        </Button>
        <Button type="submit" form={formId} size={size} disabled={busy}>
          {busy ? `Testing with ${label}…` : 'Connect'}
        </Button>
      </ModalFooter>
    </>
  );
}

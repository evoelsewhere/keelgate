'use client';

/** @tier 3 — model-gateway-scoped. Promote to src/components/ if a second feature needs this. */
import { useId, useState } from 'react';
import {
  Alert,
  Button,
  Form,
  FormField,
  Grid,
  Input,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  RadioCard,
  RadioGroup,
  Stack,
  Text,
} from '@keelgate/hades';
import { useIsDesktop, brandIcon } from '@keelgate/components';
import type { ProviderStatusWire } from '../../../_services/catalog-server';
import {
  addressProblem,
  canMarkDecisionModels,
  choicePreset,
  ENDPOINT_ENTRIES,
  parseModelIds,
  PRESET_CHOICES,
  providerNameProblem,
  type ProviderChoice,
} from '../../_utils/providers';
import { createProvider, testNewProvider } from '../../_utils/providers-api';
import {
  credentialBody,
  credentialProblems,
  EMPTY_CREDENTIAL,
  emptySettings,
  filledHeaders,
  headersValid,
  settingsBlock,
  settingsProblems,
  takesHeaders,
  type CloudSettings,
  type Credential,
  type ServiceAccount,
} from '../../_utils/cloud-providers';
import type { ProviderHeader } from '../../../_services/catalog-server';
import { TestResultLine, useConnectionTest } from './connection-test';
import { OfferModelsStep, type OfferModelsActions } from './offer-models-step';
import { ProviderApisField } from './provider-apis-field';
import { DecisionModelsField } from './decision-models-field';
import { CredentialFields } from './credential-fields';
import { CloudMoreFields, CloudSettingsFields, hasMoreProblems } from './cloud-settings-fields';
import { MoreSettings } from './more-settings';
import { HeaderRowsField } from './header-rows-field';

interface AddProviderDialogProps extends OfferModelsActions {
  onClose: () => void;
  onCreated: () => void;
}

/**
 * Adds a provider in two steps: its connection, then the models to offer. Mount
 * it only while it is open: closing unmounts it, which drops the typed credential.
 */
export function AddProviderDialog({ onClose, onCreated, ...offer }: AddProviderDialogProps) {
  const [saved, setSaved] = useState<ProviderStatusWire | null>(null);

  return (
    <Modal open onClose={onClose} size="lg" dismissOnOutsideClick={false}>
      <ModalHeader
        title="Add provider"
        description={saved ? 'Step 2 of 2: Models' : 'Step 1 of 2: Connection'}
      />
      {saved ? (
        <OfferModelsStep provider={saved} onClose={onClose} {...offer} />
      ) : (
        <ConnectionStep
          onClose={onClose}
          onSaved={(provider) => {
            setSaved(provider);
            onCreated();
          }}
        />
      )}
    </Modal>
  );
}

function ConnectionStep({
  onClose,
  onSaved,
}: {
  onClose: () => void;
  onSaved: (provider: ProviderStatusWire) => void;
}) {
  const isDesktop = useIsDesktop();
  const [choice, setChoice] = useState<ProviderChoice>('anthropic');
  /** Null until the person types a name; the choice names it until then. */
  const [typedName, setTypedName] = useState<string | null>(null);
  const [credential, setCredential] = useState<Credential>(EMPTY_CREDENTIAL);
  const [settings, setSettings] = useState<CloudSettings>(emptySettings);
  /** The project the key file filled in, so that another key may replace it. */
  const [keyProject, setKeyProject] = useState('');
  const [headers, setHeaders] = useState<ProviderHeader[]>([]);
  const [address, setAddress] = useState('');
  const [apis, setApis] = useState<string[]>([]);
  /** Set once the person ticks an API, so that a test no longer ticks them. */
  const [apisTouched, setApisTouched] = useState(false);
  const [decisionModels, setDecisionModels] = useState('');
  /** The models the endpoint itself marks, as the last test found them. */
  const [marked, setMarked] = useState<string[]>([]);
  const [submitted, setSubmitted] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const test = useConnectionTest();
  const formId = useId();

  const name = typedName ?? choice;
  const preset = choicePreset(choice);
  const compatible = preset === 'compatible';
  // A model server of your own may take no key.
  const keyOptional = choice === 'compatible';
  const title = PRESET_CHOICES.find((c) => c.value === choice)?.title ?? choice;
  const withHeaders = takesHeaders(preset);
  const credentialIssues = keyOptional ? {} : credentialProblems(preset, credential);
  const settingsIssues = settingsProblems(preset, settings);
  const problems = {
    name: providerNameProblem(name),
    address: compatible ? addressProblem(address.trim()) : null,
    apis: compatible && apis.length === 0 ? 'Choose at least one API.' : null,
  };
  /** What a test needs: everything that is sent to the provider. */
  const connectable =
    !problems.address &&
    Object.keys(credentialIssues).length === 0 &&
    Object.keys(settingsIssues).length === 0 &&
    (!withHeaders || headersValid(headers));

  /** A change of what is sent makes an earlier test answer about something else. */
  function edited<T>(set: (value: T) => void) {
    return (value: T) => {
      set(value);
      setError(null);
      setMarked([]);
      test.reset();
    };
  }

  const changeSettings = edited((next: Partial<CloudSettings>) =>
    setSettings((s) => ({ ...s, ...next })),
  );
  const changeCredential = edited((next: Partial<Credential>) =>
    setCredential((c) => ({ ...c, ...next })),
  );

  function fillProject({ projectId }: ServiceAccount) {
    setSettings((s) => (!s.projectId || s.projectId === keyProject ? { ...s, projectId } : s));
    setKeyProject(projectId);
  }

  function choose(next: ProviderChoice) {
    if (next === choice) return;
    setChoice(next);
    const entry = ENDPOINT_ENTRIES[next];
    setAddress(entry?.address ?? '');
    setApis(entry?.apis ?? []);
    setApisTouched(Boolean(entry));
    setDecisionModels('');
    setMarked([]);
    // A credential belongs to one vendor, so another choice starts without it.
    setCredential(EMPTY_CREDENTIAL);
    setSettings(emptySettings());
    setKeyProject('');
    setHeaders([]);
    setSubmitted(false);
    setError(null);
    test.reset();
  }

  const connection = () => ({
    preset,
    ...credentialBody(preset, credential),
    ...settingsBlock(preset, settings),
    ...(compatible && { base_url: address.trim() }),
    ...(withHeaders && filledHeaders(headers).length && { headers: filledHeaders(headers) }),
  });

  function handleTest() {
    setSubmitted(true);
    if (!connectable) return;
    void test.run(async () => {
      // A test that names no API also asks which the endpoint serves.
      const res = await testNewProvider(connection());
      if (res.ok) {
        const found = res.data.data;
        setMarked(found.decision_models ?? []);
        if (!apisTouched && found.apis?.length) setApis(found.apis);
      }
      return res;
    });
  }

  function handleApis(next: string[]) {
    setApisTouched(true);
    setApis(next);
    setError(null);
  }

  async function handleSave() {
    setSubmitted(true);
    if (saving || !connectable || Object.values(problems).some(Boolean)) return;
    setSaving(true);
    setError(null);
    const named = parseModelIds(decisionModels);
    const res = await createProvider({
      name,
      ...(choice !== 'compatible' && { display_name: title }),
      ...connection(),
      ...(compatible && { apis }),
      ...(compatible && canMarkDecisionModels(apis) && named.length && { decision_models: named }),
    });
    setSaving(false);
    if (!res.ok) {
      setError(
        res.code === 'resource_exists'
          ? `A provider named ${name} already exists. Choose another name.`
          : res.message,
      );
      return;
    }
    setCredential(EMPTY_CREDENTIAL);
    onSaved(res.data.data);
  }

  const shown = (problem: string | null) => (submitted && problem ? { error: problem } : {});
  const size = isDesktop ? 'sm' : 'lg';

  return (
    <>
      <ModalBody flushY>
        {/* Outside the form: inside one, the radio group also sends a click to its card. */}
        <RadioGroup
          aria-label="Provider"
          value={choice}
          onValueChange={(v) => choose(v as ProviderChoice)}
        >
          {/* Titles only, so that all eight are in sight; the chosen one is described below. */}
          <Grid cols={{ base: 2, sm: 4 }} gap="snug">
            {PRESET_CHOICES.map((entry) => (
              <RadioCard
                key={entry.value}
                value={entry.value}
                selected={choice === entry.value}
                onSelect={(v) => choose(v as ProviderChoice)}
                icon={brandIcon(entry.value) ?? 'server'}
                title={entry.title}
              />
            ))}
          </Grid>
        </RadioGroup>
        <Text size="supporting" color="muted">
          {PRESET_CHOICES.find((c) => c.value === choice)?.description}
        </Text>

        <Form
          id={formId}
          aria-label="Connection"
          gap="comfortable"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            void handleSave();
          }}
        >
          <FormField
            label="Name"
            hint="Used in model routes and usage records. It cannot be changed later."
            {...shown(problems.name)}
          >
            <Input mono value={name} onChange={(e) => edited(setTypedName)(e.target.value)} />
          </FormField>

          {compatible && (
            <>
              <FormField label="Address" {...shown(problems.address)}>
                <Input
                  type="url"
                  mono
                  placeholder="https://openrouter.ai/api/v1"
                  value={address}
                  onChange={(e) => edited(setAddress)(e.target.value)}
                />
              </FormField>
              <ProviderApisField value={apis} onChange={handleApis} />
              {submitted && problems.apis && <Alert variant="error">{problems.apis}</Alert>}
              {/* OpenRouter marks its decision models itself. */}
              {choice !== 'openrouter' && (
                <DecisionModelsField
                  apis={apis}
                  marked={marked}
                  value={decisionModels}
                  onChange={setDecisionModels}
                />
              )}
            </>
          )}

          <CloudSettingsFields
            preset={preset}
            value={settings}
            onChange={changeSettings}
            problems={submitted ? settingsIssues : {}}
          />

          <CredentialFields
            key={choice}
            preset={preset}
            value={credential}
            onChange={changeCredential}
            onServiceAccount={fillProject}
            problems={submitted ? credentialIssues : {}}
            keyOptional={keyOptional}
          />

          <MoreSettings
            key={`more-${choice}`}
            forceOpen={
              submitted &&
              (hasMoreProblems(settingsIssues) || (withHeaders && !headersValid(headers)))
            }
          >
            {withHeaders ? (
              <HeaderRowsField
                value={headers}
                onChange={edited(setHeaders)}
                submitted={submitted}
              />
            ) : (
              <CloudMoreFields
                preset={preset}
                value={settings}
                onChange={changeSettings}
                problems={submitted ? settingsIssues : {}}
              />
            )}
          </MoreSettings>

          <Stack gap="snug" align="start">
            <Button
              type="button"
              variant="outline"
              size={size}
              disabled={test.running}
              onClick={handleTest}
            >
              Test connection
            </Button>
            <TestResultLine state={test.state} />
          </Stack>

          {error && (
            <Alert variant="error">
              <Text size="supporting">{error}</Text>
            </Alert>
          )}
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size={size} onClick={onClose} disabled={saving}>
          Cancel
        </Button>
        <Button type="submit" form={formId} size={size} disabled={saving}>
          {saving ? 'Saving…' : 'Save provider'}
        </Button>
      </ModalFooter>
    </>
  );
}

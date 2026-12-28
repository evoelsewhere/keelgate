'use client';

/** @tier 3 — model-gateway-scoped. Promote to src/components/ if a second feature needs this. */
import { useId, useState } from 'react';
import {
  Alert,
  Anchor,
  Button,
  Form,
  FormField,
  Grid,
  Input,
  Modal,
  ModalBody,
  ModalColumns,
  ModalFooter,
  ModalHeader,
  RadioCard,
  RadioGroup,
  Stack,
  Text,
  Textarea,
} from '@keelgate/hades';
import { useIsDesktop, brandIcon } from '@keelgate/components';
import type { ProviderHeader, ProviderStatusWire } from '../../../_services/catalog-server';
import {
  addressProblem,
  canMarkDecisionModels,
  parseModelIds,
  providerNameProblem,
  type ProviderPreset,
} from '../../_utils/providers';
import {
  foundryOrigin,
  keyLimits,
  listedHost,
  OPENAI,
  OWN_ENDPOINT,
  type ListedProvider,
} from '../../_utils/evo-providers';
import { createProvider, testNewProvider } from '../../_utils/providers-api';
import {
  credentialProblems,
  EMPTY_CREDENTIAL,
  filledHeaders,
  headersValid,
  settingsProblems,
  settingsOf,
  takesHeaders,
} from '../../_utils/cloud-providers';
import { TestResultLine, useConnectionTest } from './connection-test';
import { OfferModelsStep, type OfferModelsActions } from './offer-models-step';
import { ProviderApisField } from './provider-apis-field';
import { DecisionModelsField } from './decision-models-field';
import { CredentialFields } from './credential-fields';
import { CloudSettingsFields } from './cloud-settings-fields';
import { MoreSettings } from './more-settings';
import { HeaderRowsField } from './header-rows-field';
import { EvoProviderList, ListedProviderMark } from './evo-provider-list';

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
    <Modal open onClose={onClose} size="wide" dismissOnOutsideClick={false}>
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

type Card = 'claude' | 'openai' | 'evo';

function ConnectionStep({
  onClose,
  onSaved,
}: {
  onClose: () => void;
  onSaved: (provider: ProviderStatusWire) => void;
}) {
  const isDesktop = useIsDesktop();
  const [card, setCard] = useState<Card>('claude');
  const [listed, setListed] = useState<ListedProvider | null>(null);
  /** Set once the person went back to the list from a provider. */
  const [returned, setReturned] = useState(false);
  const [saving, setSaving] = useState(false);
  const formId = useId();
  const size = isDesktop ? 'sm' : 'lg';

  function choose(next: Card) {
    if (next === card || saving) return;
    setCard(next);
    setListed(null);
    setReturned(false);
  }

  const form = { formId, saving, onSaving: setSaving, onSaved };

  return (
    <>
      <ModalBody flushY>
        {/* Outside the form: inside one, the radio group also sends a click to its card. */}
        <RadioGroup
          aria-label="Provider"
          value={card}
          onValueChange={(v) => choose(v as Card)}
          disabled={saving}
        >
          <Grid cols={{ base: 2, sm: 3 }} gap="snug">
            <RadioCard
              value="claude"
              selected={card === 'claude'}
              onSelect={() => choose('claude')}
              icon="claude"
              title="Claude"
              description="Claude models, with your Anthropic API key."
            />
            <RadioCard
              value="openai"
              selected={card === 'openai'}
              onSelect={() => choose('openai')}
              icon={brandIcon('openai') ?? 'layers'}
              title="OpenAI"
              description="GPT models, with your OpenAI API key."
            />
            <RadioCard
              value="evo"
              selected={card === 'evo'}
              onSelect={() => choose('evo')}
              icon={brandIcon('evo') ?? 'layers'}
              title="Evo Harness"
              description="Models of DeepSeek, Kimi and hundreds of other providers."
            />
          </Grid>
        </RadioGroup>

        {card === 'claude' && <ConnectionForm key="claude" listed={null} {...form} />}
        {card === 'openai' && <ConnectionForm key="openai" listed={OPENAI} {...form} />}
        {card === 'evo' && !listed && <EvoProviderList onChoose={setListed} autoFocus={returned} />}
        {card === 'evo' && listed && (
          <>
            <Stack direction="horizontal" align="center" justify="between" gap="snug">
              <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
                <ListedProviderMark provider={listed} />
                <Stack gap="none" minWidth="none">
                  <Text size="supporting" weight="heavy">
                    {listed.name}
                  </Text>
                  <Text size="caption" color="muted" truncate>
                    {listedHost(listed)}
                  </Text>
                </Stack>
              </Stack>
              <Button
                type="button"
                variant="outline"
                size={size}
                disabled={saving}
                // The list, where the focus was, is gone.
                autoFocus
                aria-label="Change provider"
                onClick={() => {
                  setListed(null);
                  setReturned(true);
                }}
              >
                Change
              </Button>
            </Stack>
            <ConnectionForm key={listed.id} listed={listed} {...form} />
          </>
        )}
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size={size} onClick={onClose} disabled={saving}>
          Cancel
        </Button>
        {(card !== 'evo' || listed) && (
          <Button type="submit" form={formId} size={size} disabled={saving}>
            {saving ? 'Saving…' : 'Save provider'}
          </Button>
        )}
      </ModalFooter>
    </>
  );
}

interface ConnectionFormProps {
  /** Null for Claude, whose address the gateway knows. */
  listed: ListedProvider | null;
  formId: string;
  saving: boolean;
  onSaving: (saving: boolean) => void;
  onSaved: (provider: ProviderStatusWire) => void;
}

/** A provider with no setting of its own, for the empty value of each. */
const NOTHING_SET: ProviderStatusWire = {
  name: '',
  resource: '',
  type: 'compatible',
  credential_mode: 'none',
  status: 'pending',
  model_count: 0,
};

function presetOf(listed: ListedProvider | null): ProviderPreset {
  if (!listed) return 'anthropic';
  // From its card and from the list alike: the gateway prices this preset as OpenAI.
  if (listed.id === OPENAI.id) return 'openai';
  if (listed.form === 'bedrock') return 'bedrock';
  return listed.form === 'foundry' ? 'azure' : 'compatible';
}

/** What one provider needs. Mount it anew for another one: a credential belongs to one vendor. */
function ConnectionForm({ listed, formId, saving, onSaving, onSaved }: ConnectionFormProps) {
  const isDesktop = useIsDesktop();
  const own = listed?.id === OWN_ENDPOINT.id;
  const [name, setName] = useState(listed?.id ?? 'anthropic');
  const [credential, setCredential] = useState(EMPTY_CREDENTIAL);
  const [headers, setHeaders] = useState<ProviderHeader[]>([]);
  const [address, setAddress] = useState(listed?.address ?? '');
  const [region, setRegion] = useState('');
  /** A Foundry resource, as the person gave it, and what is deployed in it. */
  const [resource, setResource] = useState('');
  const [deployments, setDeployments] = useState('');
  const [apis, setApis] = useState<string[]>(listed?.apis ?? []);
  /** Set once the person ticks an API, so that a test no longer ticks them. */
  const [apisTouched, setApisTouched] = useState(false);
  const [decisionModels, setDecisionModels] = useState('');
  /** The models the endpoint itself marks, as the last test found them. */
  const [marked, setMarked] = useState<string[]>([]);
  const [submitted, setSubmitted] = useState(false);
  /** The name that a save found taken. */
  const [taken, setTaken] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const test = useConnectionTest();

  const preset = presetOf(listed);
  const endpoint = preset === 'compatible';
  const origin = foundryOrigin(resource);
  // A model server of your own may take no key.
  const credentialIssues = own ? {} : credentialProblems('compatible', credential);
  const regionIssues =
    preset === 'bedrock' ? settingsProblems(preset, { ...settingsOf(NOTHING_SET), region }) : {};
  const problems = {
    name:
      name === taken
        ? `A provider named ${name} already exists. Choose another name.`
        : providerNameProblem(name),
    address: endpoint ? addressProblem(address.trim()) : null,
    resource:
      preset !== 'azure' || origin
        ? null
        : resource.trim()
          ? 'Enter the name of the resource, such as my-resource, or its https address.'
          : 'Enter the resource.',
    deployments:
      preset === 'azure' && parseModelIds(deployments).length === 0
        ? 'Enter at least one deployment.'
        : null,
    apis: own && apis.length === 0 ? 'Choose at least one API.' : null,
  };
  /** What a test needs: everything that is sent to the provider. */
  const connectable =
    !problems.address &&
    !problems.resource &&
    Object.keys(regionIssues).length === 0 &&
    Object.keys(credentialIssues).length === 0 &&
    headersValid(headers);

  /** A change of what is sent makes an earlier test answer about something else. */
  function edited<T>(set: (value: T) => void) {
    return (value: T) => {
      set(value);
      setError(null);
      setMarked([]);
      test.reset();
    };
  }

  const connection = () => ({
    preset,
    ...(credential.apiKey.trim() && { api_key: credential.apiKey.trim() }),
    ...(endpoint && { base_url: address.trim() }),
    ...(preset === 'bedrock' && { bedrock: { region: region.trim() } }),
    ...(preset === 'azure' &&
      origin && {
        // The version v1 serves the models of every vendor, and Claude has an address of its own.
        azure: { endpoint: origin, api_version: 'v1', anthropic_endpoint: `${origin}/anthropic` },
      }),
    ...(filledHeaders(headers).length && { headers: filledHeaders(headers) }),
  });

  function handleTest() {
    setSubmitted(true);
    if (!connectable) return;
    void test.run(async () => {
      // A test that names no API also asks which the endpoint serves.
      const res = await testNewProvider({ ...connection(), ...(endpoint && !own && { apis }) });
      if (res.ok) {
        const found = res.data.data;
        setMarked(found.decision_models ?? []);
        if (own && !apisTouched && found.apis?.length) setApis(found.apis);
      }
      return res;
    });
  }

  async function handleSave() {
    setSubmitted(true);
    if (saving || !connectable || Object.values(problems).some(Boolean)) return;
    onSaving(true);
    setError(null);
    const named = parseModelIds(decisionModels);
    const res = await createProvider({
      name,
      ...(!own && { display_name: listed?.name ?? 'Anthropic' }),
      ...connection(),
      ...(endpoint && { apis }),
      ...(preset === 'azure' && { models: parseModelIds(deployments) }),
      ...(own && canMarkDecisionModels(apis) && named.length && { decision_models: named }),
    });
    onSaving(false);
    if (!res.ok) {
      if (res.code === 'resource_exists') setTaken(name);
      else setError(res.message);
      return;
    }
    setCredential(EMPTY_CREDENTIAL);
    onSaved(res.data.data);
  }

  const shown = (problem: string | null) => (submitted && problem ? { error: problem } : {});

  const nameField = (
    <FormField
      label="Name"
      hint="Used in model routes and usage records. It cannot be changed later."
      {...shown(problems.name)}
    >
      <Input mono value={name} onChange={(e) => edited(setName)(e.target.value)} />
    </FormField>
  );
  const addressField = (
    <FormField label="Address" {...shown(problems.address)}>
      <Input
        type="url"
        mono
        placeholder="https://models.example.com/v1"
        value={address}
        onChange={(e) => edited(setAddress)(e.target.value)}
      />
    </FormField>
  );
  // A listed provider brings its name and address, so both wait under More settings.
  const filledIn = Boolean(listed) && !own;

  return (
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
      {own ? (
        <ModalColumns>
          {nameField}
          {addressField}
        </ModalColumns>
      ) : (
        !filledIn && nameField
      )}
      {own && (
        <>
          <ProviderApisField
            value={apis}
            onChange={(next) => {
              setApisTouched(true);
              setApis(next);
              setError(null);
            }}
          />
          {submitted && problems.apis && <Alert variant="error">{problems.apis}</Alert>}
          <DecisionModelsField
            apis={apis}
            marked={marked}
            value={decisionModels}
            onChange={setDecisionModels}
          />
        </>
      )}

      <CloudSettingsFields
        preset={preset === 'bedrock' ? preset : 'compatible'}
        value={{ ...settingsOf(NOTHING_SET), region }}
        onChange={(next) => edited(setRegion)(next.region ?? '')}
        problems={submitted ? regionIssues : {}}
      />
      {preset === 'azure' && (
        <>
          <FormField
            label="Resource"
            hint="The name of your Foundry resource, or its address."
            {...shown(problems.resource)}
          >
            <Input
              mono
              autoComplete="off"
              spellCheck={false}
              placeholder="my-resource"
              value={resource}
              onChange={(e) => edited(setResource)(e.target.value)}
            />
          </FormField>
          <FormField
            label="Deployments, one per line"
            hint="The names your models are deployed under, such as gpt-5.1."
            {...shown(problems.deployments)}
          >
            <Textarea
              mono
              rows={2}
              value={deployments}
              onChange={(e) => edited(setDeployments)(e.target.value)}
            />
          </FormField>
        </>
      )}

      <Stack gap="snug">
        <CredentialFields
          preset="compatible"
          value={credential}
          onChange={edited((next) => setCredential((c) => ({ ...c, ...next })))}
          problems={submitted ? credentialIssues : {}}
          keyOptional={own}
        />
        {listed && keyLimits(listed) && (
          <Text size="caption" color="muted">
            {keyLimits(listed)}
          </Text>
        )}
        {listed && <KeyLink provider={listed} />}
      </Stack>

      <MoreSettings
        forceOpen={
          submitted &&
          (!headersValid(headers) || (filledIn && Boolean(problems.name || problems.address)))
        }
      >
        {filledIn && nameField}
        {filledIn && endpoint && addressField}
        {takesHeaders(preset) && (
          <HeaderRowsField value={headers} onChange={edited(setHeaders)} submitted={submitted} />
        )}
      </MoreSettings>

      <Stack gap="snug" align="start">
        <Button
          type="button"
          variant="outline"
          size={isDesktop ? 'sm' : 'lg'}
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
  );
}

/** Where a person gets a key, or else the documentation that says so. */
function KeyLink({ provider }: { provider: ListedProvider }) {
  const url = provider.keysUrl ?? provider.docsUrl;
  if (!url) return null;
  return (
    <Text size="caption">
      <Anchor href={url} target="_blank" rel="noopener noreferrer">
        {provider.keysUrl ? 'Get an API key' : `Documentation of ${provider.name}`}
      </Anchor>
    </Text>
  );
}

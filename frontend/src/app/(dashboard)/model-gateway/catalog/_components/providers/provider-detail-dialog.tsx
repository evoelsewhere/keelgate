'use client';

/** @tier 3 — model-gateway-scoped. Promote to src/components/ if a second feature needs this. */
import { useId, useState } from 'react';
import {
  Alert,
  Button,
  ConfirmDialog,
  FactList,
  Form,
  FormField,
  Input,
  Modal,
  ModalBody,
  ModalColumns,
  ModalFooter,
  ModalHeader,
  SegmentedControl,
  Stack,
  Text,
  Textarea,
} from '@keelgate/hades';
import type { Fact } from '@keelgate/hades';
import { LocalTime, useIsDesktop } from '@keelgate/components';
import type { ProviderStatusWire } from '../../../_services/catalog-server';
import { StatusLabel } from '../../../_components/status-label';
import { providerTitle } from '../../_utils/catalog-constants';
import {
  addressProblem,
  credentialWords,
  isConsoleProvider,
  parseModelIds,
  presetTitle,
  apiLabel,
  canMarkDecisionModels,
  providerStatus,
} from '../../_utils/providers';
import {
  deleteProvider,
  replaceProviderCredential,
  testSavedProvider,
  updateProvider,
  type UpdateProviderBody,
} from '../../_utils/providers-api';
import {
  credentialBody,
  credentialNoun,
  credentialProblems,
  EMPTY_CREDENTIAL,
  filledHeaders,
  headersValid,
  settingsBlock,
  settingsOf,
  settingsProblems,
  takesHeaders,
  type CloudSettings,
  type Credential,
} from '../../_utils/cloud-providers';
import { TestResultLine, useConnectionTest } from './connection-test';
import { OfferModelsStep, type OfferModelsActions } from './offer-models-step';
import { ProviderApisField } from './provider-apis-field';
import { DecisionModelsField } from './decision-models-field';
import { CredentialFields } from './credential-fields';
import { CloudMoreFields, CloudSettingsFields, hasMoreProblems } from './cloud-settings-fields';
import { MoreSettings } from './more-settings';
import { HeaderRowsField } from './header-rows-field';

interface ProviderDetailDialogProps extends OfferModelsActions {
  provider: ProviderStatusWire;
  /** The person may change providers: they hold the scope and authoring is on. */
  canChange: boolean;
  onClose: () => void;
  /** Reads the providers again after a change. */
  onChanged: () => Promise<void> | void;
}

type View = 'facts' | 'edit' | 'key' | 'offer';

const capital = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);

/** Where a provider is reached: the settings of a cloud provider, else its one address or region. */
function settingFacts(p: ProviderStatusWire): Fact[] {
  const mono = (label: string, value: string | undefined): Fact[] =>
    value ? [{ label, value, mono: true }] : [];
  if (p.bedrock) {
    return [
      ...mono('Region', p.bedrock.region),
      ...mono('Role to assume', p.bedrock.assume_role_arn),
      ...mono('External id', p.bedrock.external_id),
    ];
  }
  if (p.vertexai) {
    return [
      ...mono('Project', p.vertexai.project_id),
      ...mono('Location', p.vertexai.location),
      ...mono('Location of Claude models', p.vertexai.anthropic_location),
    ];
  }
  if (p.azure) {
    return [
      ...mono('Endpoint', p.azure.endpoint),
      ...mono('API version', p.azure.api_version),
      ...mono('Endpoint of Claude models', p.azure.anthropic_endpoint),
    ];
  }
  return [{ label: 'Region or endpoint', value: p.location || '—', mono: true }];
}

function facts(p: ProviderStatusWire): Fact[] {
  const status = providerStatus(p.status);
  const apis = p.apis?.map(apiLabel);
  return [
    {
      label: 'Status',
      value: (
        <Stack gap="tight" align="start">
          <StatusLabel status={status.dot}>{status.label}</StatusLabel>
          {p.error && (
            <Text size="caption" color="muted">
              {p.error}
            </Text>
          )}
        </Stack>
      ),
    },
    {
      label: 'Managed',
      value: isConsoleProvider(p) ? 'In the console' : 'Managed in files',
    },
    ...(isConsoleProvider(p)
      ? [{ label: 'Kind', value: presetTitle(p.preset) }]
      : [{ label: 'Resource', value: `InferenceProvider/${p.resource}`, mono: true }]),
    ...settingFacts(p),
    ...(p.headers?.length
      ? [
          {
            label: 'Extra headers',
            value: (
              <Stack gap="tight">
                {p.headers.map((h) => (
                  <Text key={h.name} size="supporting" mono style={{ overflowWrap: 'anywhere' }}>
                    {h.name}: {h.value}
                  </Text>
                ))}
              </Stack>
            ),
          },
        ]
      : []),
    ...(apis?.length ? [{ label: 'APIs', value: apis.join(', ') }] : []),
    ...(p.decision_models?.length
      ? [{ label: 'Named decision models', value: p.decision_models.join(', '), mono: true }]
      : []),
    ...(isConsoleProvider(p)
      ? [
          {
            label: capital(credentialNoun(p.preset)),
            value: p.credential_updated_at ? (
              <>
                Last changed <LocalTime at={p.credential_updated_at} />
              </>
            ) : (
              'None'
            ),
          },
        ]
      : [
          {
            label: 'Credentials',
            value: p.assume_role_arn
              ? `${credentialWords(p)}, assumes ${p.assume_role_arn}`
              : credentialWords(p),
          },
        ]),
    { label: 'Models', value: String(p.model_count) },
    {
      label: 'Last discovery',
      value: p.last_discovered_at ? <LocalTime at={p.last_discovered_at} /> : '—',
    },
  ];
}

export function ProviderDetailDialog({
  provider,
  canChange,
  onClose,
  onChanged,
  onModelCreated,
  onOpenVirtualModel,
}: ProviderDetailDialogProps) {
  const isDesktop = useIsDesktop();
  const size = isDesktop ? 'sm' : 'lg';
  const [view, setView] = useState<View>('facts');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [deleteError, setDeleteError] = useState<string | null>(null);
  const [inUse, setInUse] = useState<string[]>([]);
  const test = useConnectionTest();

  const editable = canChange && isConsoleProvider(provider);
  const enabled = provider.enabled ?? provider.status !== 'disabled';

  function back() {
    setView('facts');
    setError(null);
    test.reset();
  }

  async function saved() {
    await onChanged();
    back();
  }

  async function toggleEnabled() {
    setBusy(true);
    setError(null);
    const res = await updateProvider(provider.resource, {
      version: provider.version ?? 0,
      display_name: provider.display_name ?? '',
      enabled: !enabled,
      models: provider.models ?? [],
    });
    if (res.ok) await onChanged();
    else setError(res.message);
    setBusy(false);
  }

  function closeDelete() {
    setConfirmDelete(false);
    setDeleteError(null);
    setInUse([]);
  }

  async function handleDelete() {
    setBusy(true);
    setDeleteError(null);
    setInUse([]);
    const res = await deleteProvider(provider.resource);
    setBusy(false);
    if (res.ok) {
      closeDelete();
      onClose();
      await onChanged();
      return;
    }
    if (res.code === 'provider_in_use') {
      setInUse(res.virtualModels);
      setDeleteError(
        'These virtual models route to this provider. Change or delete them, then delete the provider.',
      );
    } else {
      setDeleteError(res.message);
    }
  }

  const fullName = providerTitle(provider.name);
  const titles: Record<View, string> = {
    facts: provider.display_name || fullName,
    edit: 'Edit provider',
    key: `Replace ${credentialNoun(provider.preset)}`,
    offer: 'Offer models',
  };

  return (
    <>
      <Modal
        open
        onClose={onClose}
        // The facts carry five actions, which `lg` breaks onto a second line.
        size={view === 'edit' ? 'wide' : view === 'facts' ? 'xl' : 'lg'}
        dismissOnOutsideClick={view === 'facts'}
      >
        <ModalHeader
          title={titles[view]}
          {...(titles[view] !== fullName && { description: fullName })}
        />

        {view === 'facts' && (
          <>
            <ModalBody flushY>
              <FactList facts={facts(provider)} stacked={!isDesktop} />
              {editable && (
                <Stack gap="snug" align="start">
                  <Stack direction="horizontal" gap="snug" wrap>
                    <Button
                      variant="outline"
                      size={size}
                      disabled={test.running}
                      onClick={() => void test.run(() => testSavedProvider(provider.resource))}
                    >
                      Test connection
                    </Button>
                    <Button variant="outline" size={size} onClick={() => setView('edit')}>
                      Edit
                    </Button>
                    <Button
                      variant="outline"
                      size={size}
                      onClick={() => {
                        test.reset();
                        setView('key');
                      }}
                    >
                      Replace {credentialNoun(provider.preset)}
                    </Button>
                    <Button
                      variant="outline"
                      size={size}
                      disabled={busy}
                      onClick={() => void toggleEnabled()}
                    >
                      {enabled ? 'Disable' : 'Enable'}
                    </Button>
                    <Button variant="ghost" size={size} onClick={() => setConfirmDelete(true)}>
                      Delete
                    </Button>
                  </Stack>
                  <TestResultLine state={test.state} />
                </Stack>
              )}
              {error && <Alert variant="error">{error}</Alert>}
            </ModalBody>
            <ModalFooter>
              <Button variant="ghost" size={size} onClick={onClose}>
                Close
              </Button>
              {canChange && enabled && (
                <Button size={size} onClick={() => setView('offer')}>
                  Offer models
                </Button>
              )}
            </ModalFooter>
          </>
        )}

        {view === 'edit' && <EditProvider provider={provider} onCancel={back} onSaved={saved} />}
        {view === 'key' && <ReplaceKey provider={provider} onCancel={back} onSaved={saved} />}
        {view === 'offer' && (
          <OfferModelsStep
            provider={provider}
            onClose={back}
            onModelCreated={onModelCreated}
            onOpenVirtualModel={onOpenVirtualModel}
          />
        )}
      </Modal>

      <ConfirmDialog
        open={confirmDelete}
        title="Delete provider"
        description={`Delete ${providerTitle(provider.name)} and its stored key? This cannot be undone.`}
        confirmLabel="Delete"
        confirming={busy}
        error={deleteError}
        onConfirm={() => void handleDelete()}
        onClose={closeDelete}
      >
        {inUse.length > 0 && (
          <Stack gap="tight" align="start">
            {inUse.map((id) => (
              <Button key={id} variant="outline" size="sm" onClick={() => onOpenVirtualModel(id)}>
                Open {id}
              </Button>
            ))}
          </Stack>
        )}
      </ConfirmDialog>
    </>
  );
}

interface SubViewProps {
  provider: ProviderStatusWire;
  onCancel: () => void;
  onSaved: () => Promise<void>;
}

function EditProvider({ provider, onCancel, onSaved }: SubViewProps) {
  const isDesktop = useIsDesktop();
  const size = isDesktop ? 'sm' : 'lg';
  // The version the form was filled from: a later change by someone else is refused.
  const [version] = useState(provider.version ?? 0);
  const compatible = provider.preset === 'compatible';
  const [displayName, setDisplayName] = useState(provider.display_name ?? '');
  const [address, setAddress] = useState(provider.location ?? '');
  const [apis, setApis] = useState(provider.apis ?? []);
  const [models, setModels] = useState((provider.models ?? []).join('\n'));
  const [decisionModels, setDecisionModels] = useState((provider.decision_models ?? []).join('\n'));
  const preset = provider.preset || 'compatible';
  const [settings, setSettings] = useState<CloudSettings>(() => settingsOf(provider));
  const [headers, setHeaders] = useState(() => provider.headers ?? []);
  const [apiKey, setApiKey] = useState('');
  const [keyRequired, setKeyRequired] = useState(false);
  const [submitted, setSubmitted] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const formId = useId();

  const addressChanged = compatible && address.trim() !== (provider.location ?? '');
  const stored = settingsOf(provider);
  const endpointChanged =
    preset === 'azure' &&
    (settings.endpoint.trim() !== stored.endpoint ||
      settings.anthropicEndpoint.trim() !== stored.anthropicEndpoint);
  const needsKey =
    keyRequired || endpointChanged || (addressChanged && Boolean(provider.credential_updated_at));
  // A block and the headers go only when changed: absent keeps what is stored.
  const block = settingsBlock(preset, settings);
  const blockChanged = JSON.stringify(block) !== JSON.stringify(settingsBlock(preset, stored));
  const headersChanged =
    takesHeaders(preset) &&
    JSON.stringify(filledHeaders(headers)) !==
      JSON.stringify(filledHeaders(provider.headers ?? []));
  const settingsIssues = settingsProblems(preset, settings);
  const problems = {
    address: compatible ? addressProblem(address.trim()) : null,
    apis: compatible && apis.length === 0 ? 'Choose at least one API.' : null,
    key: needsKey && !apiKey.trim() ? 'Enter the API key for the new address.' : null,
    settings: Object.keys(settingsIssues).length > 0 ? 'Fix the settings.' : null,
    headers: takesHeaders(preset) && !headersValid(headers) ? 'Fix the headers.' : null,
  };

  async function save() {
    setSubmitted(true);
    if (busy || Object.values(problems).some(Boolean)) return;
    setBusy(true);
    setError(null);
    const body: UpdateProviderBody = {
      version,
      display_name: displayName.trim(),
      enabled: provider.enabled ?? true,
      models: parseModelIds(models),
      ...(addressChanged && { base_url: address.trim() }),
      ...(compatible && { apis }),
      // An empty list clears the names. Without Decisions there is none to keep.
      ...(compatible &&
        canMarkDecisionModels(apis) && { decision_models: parseModelIds(decisionModels) }),
      ...(needsKey && { api_key: apiKey.trim() }),
      ...(blockChanged && block),
      ...(headersChanged && { headers: filledHeaders(headers) }),
    };
    const res = await updateProvider(provider.resource, body);
    if (!res.ok) {
      setBusy(false);
      if (res.code === 'credential_required') setKeyRequired(true);
      setError(res.message);
      return;
    }
    setApiKey('');
    await onSaved();
  }

  return (
    <>
      <ModalBody flushY>
        <Form
          id={formId}
          aria-label="Edit provider"
          gap="comfortable"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            void save();
          }}
        >
          <ModalColumns>
            <FormField label="Display name">
              <Input value={displayName} onChange={(e) => setDisplayName(e.target.value)} />
            </FormField>
            {compatible && (
              <FormField
                label="Address"
                {...(submitted && problems.address && { error: problems.address })}
              >
                <Input
                  type="url"
                  mono
                  value={address}
                  onChange={(e) => setAddress(e.target.value)}
                />
              </FormField>
            )}
          </ModalColumns>
          {compatible && (
            <>
              <ProviderApisField value={apis} onChange={setApis} />
              {submitted && problems.apis && <Alert variant="error">{problems.apis}</Alert>}
              <DecisionModelsField
                apis={apis}
                value={decisionModels}
                onChange={setDecisionModels}
              />
            </>
          )}
          <CloudSettingsFields
            preset={preset}
            value={settings}
            onChange={(next) => setSettings((s) => ({ ...s, ...next }))}
            problems={submitted ? settingsIssues : {}}
          />
          <ModalColumns>
            {needsKey && (
              <CredentialFields
                preset={preset}
                value={{ ...EMPTY_CREDENTIAL, apiKey }}
                onChange={(next) => setApiKey(next.apiKey ?? '')}
                problems={submitted && problems.key ? { apiKey: problems.key } : {}}
                keyHint="A new address needs the key again. A stored key is only sent to the address it was saved with."
              />
            )}
            <FormField
              label="Listed models, one id per line"
              hint="Leave empty to offer every model the provider lists."
            >
              <Textarea mono rows={3} value={models} onChange={(e) => setModels(e.target.value)} />
            </FormField>
          </ModalColumns>
          <MoreSettings
            forceOpen={submitted && (hasMoreProblems(settingsIssues) || Boolean(problems.headers))}
          >
            {takesHeaders(preset) ? (
              <HeaderRowsField value={headers} onChange={setHeaders} submitted={submitted} />
            ) : (
              <CloudMoreFields
                preset={preset}
                value={settings}
                onChange={(next) => setSettings((s) => ({ ...s, ...next }))}
                problems={submitted ? settingsIssues : {}}
              />
            )}
          </MoreSettings>
          {error && <Alert variant="error">{error}</Alert>}
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size={size} onClick={onCancel} disabled={busy}>
          Cancel
        </Button>
        <Button type="submit" form={formId} size={size} disabled={busy}>
          {busy ? 'Saving…' : 'Save changes'}
        </Button>
      </ModalFooter>
    </>
  );
}

function ReplaceKey({ provider, onCancel, onSaved }: SubViewProps) {
  const isDesktop = useIsDesktop();
  const size = isDesktop ? 'sm' : 'lg';
  const preset = provider.preset || 'compatible';
  const [credential, setCredential] = useState<Credential>(EMPTY_CREDENTIAL);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const test = useConnectionTest();
  const formId = useId();
  /** Bedrock takes an API key or an access key, whichever it had before. */
  const [bedrockKind, setBedrockKind] = useState<'api' | 'access'>('api');
  const kind = preset === 'bedrock' && bedrockKind === 'api' ? 'compatible' : preset;
  const complete = Object.keys(credentialProblems(kind, credential)).length === 0;

  async function save() {
    if (busy || !complete) return;
    setBusy(true);
    setError(null);
    const res = await replaceProviderCredential(
      provider.resource,
      credentialBody(kind, credential),
    );
    if (!res.ok) {
      setBusy(false);
      setError(res.message);
      return;
    }
    setCredential(EMPTY_CREDENTIAL);
    await onSaved();
  }

  return (
    <>
      <ModalBody flushY>
        <Form
          id={formId}
          aria-label="New credential"
          gap="comfortable"
          onSubmit={(e) => {
            e.preventDefault();
            void save();
          }}
        >
          {preset === 'bedrock' && (
            <SegmentedControl
              aria-label="Kind of credential"
              value={bedrockKind}
              onChange={(next) => {
                setBedrockKind(next as 'api' | 'access');
                setCredential(EMPTY_CREDENTIAL);
                test.reset();
              }}
              options={[
                { value: 'api', label: 'API key' },
                { value: 'access', label: 'Access key' },
              ]}
            />
          )}
          <CredentialFields
            replacing
            preset={kind}
            value={credential}
            keyHint="The old key stays in use until you save."
            onChange={(next) => {
              setCredential((c) => ({ ...c, ...next }));
              setError(null);
              test.reset();
            }}
          />
          <Stack gap="snug" align="start">
            <Button
              type="button"
              variant="outline"
              size={size}
              disabled={!complete || test.running}
              onClick={() =>
                void test.run(() =>
                  testSavedProvider(provider.resource, credentialBody(kind, credential)),
                )
              }
            >
              Test new key
            </Button>
            <TestResultLine state={test.state} />
          </Stack>
          {error && <Alert variant="error">{error}</Alert>}
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size={size} onClick={onCancel} disabled={busy}>
          Cancel
        </Button>
        <Button type="submit" form={formId} size={size} disabled={!complete || busy}>
          {busy ? 'Saving…' : 'Save key'}
        </Button>
      </ModalFooter>
    </>
  );
}

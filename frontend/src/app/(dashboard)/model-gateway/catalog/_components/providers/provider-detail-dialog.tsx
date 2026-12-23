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
  ModalFooter,
  ModalHeader,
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
  replaceProviderKey,
  testSavedProvider,
  updateProvider,
  type UpdateProviderBody,
} from '../../_utils/providers-api';
import { TestResultLine, useConnectionTest } from './connection-test';
import { OfferModelsStep, type OfferModelsActions } from './offer-models-step';
import { ProviderApisField } from './provider-apis-field';
import { DecisionModelsField } from './decision-models-field';
import { ProviderKeyField } from './provider-key-field';

interface ProviderDetailDialogProps extends OfferModelsActions {
  provider: ProviderStatusWire;
  /** The person may change providers: they hold the scope and authoring is on. */
  canChange: boolean;
  onClose: () => void;
  /** Reads the providers again after a change. */
  onChanged: () => Promise<void> | void;
}

type View = 'facts' | 'edit' | 'key' | 'offer';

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
    { label: 'Region or endpoint', value: p.location || '—', mono: true },
    ...(apis?.length ? [{ label: 'APIs', value: apis.join(', ') }] : []),
    ...(p.decision_models?.length
      ? [{ label: 'Named decision models', value: p.decision_models.join(', '), mono: true }]
      : []),
    ...(isConsoleProvider(p)
      ? [
          {
            label: 'API key',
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
    key: 'Replace key',
    offer: 'Offer models',
  };

  return (
    <>
      <Modal open onClose={onClose} size="lg" dismissOnOutsideClick={view === 'facts'}>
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
                      Replace key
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
  const [apiKey, setApiKey] = useState('');
  const [keyRequired, setKeyRequired] = useState(false);
  const [submitted, setSubmitted] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const formId = useId();

  const addressChanged = compatible && address.trim() !== (provider.location ?? '');
  const needsKey = keyRequired || (addressChanged && Boolean(provider.credential_updated_at));
  const problems = {
    address: compatible ? addressProblem(address.trim()) : null,
    apis: compatible && apis.length === 0 ? 'Choose at least one API.' : null,
    key: needsKey && !apiKey.trim() ? 'Enter the API key for the new address.' : null,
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
          <FormField label="Display name">
            <Input value={displayName} onChange={(e) => setDisplayName(e.target.value)} />
          </FormField>
          {compatible && (
            <>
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
              <ProviderApisField value={apis} onChange={setApis} />
              {submitted && problems.apis && <Alert variant="error">{problems.apis}</Alert>}
              <DecisionModelsField
                apis={apis}
                value={decisionModels}
                onChange={setDecisionModels}
              />
            </>
          )}
          {needsKey && (
            <>
              <ProviderKeyField
                label="API key"
                hint="A new address needs the key again. A stored key is only sent to the address it was saved with."
                value={apiKey}
                onChange={setApiKey}
              />
              {submitted && problems.key && <Alert variant="error">{problems.key}</Alert>}
            </>
          )}
          <FormField
            label="Listed models, one id per line"
            hint="Leave empty to offer every model the provider lists."
          >
            <Textarea mono rows={3} value={models} onChange={(e) => setModels(e.target.value)} />
          </FormField>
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
  const [apiKey, setApiKey] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const test = useConnectionTest();
  const formId = useId();
  const key = apiKey.trim();

  async function save() {
    if (busy || !key) return;
    setBusy(true);
    setError(null);
    const res = await replaceProviderKey(provider.resource, key);
    if (!res.ok) {
      setBusy(false);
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
          aria-label="Replace key"
          gap="comfortable"
          onSubmit={(e) => {
            e.preventDefault();
            void save();
          }}
        >
          <ProviderKeyField
            label="New API key"
            hint="The old key stays in use until you save."
            value={apiKey}
            onChange={(value) => {
              setApiKey(value);
              setError(null);
              test.reset();
            }}
          />
          <Stack gap="snug" align="start">
            <Button
              type="button"
              variant="outline"
              size={size}
              disabled={!key || test.running}
              onClick={() => void test.run(() => testSavedProvider(provider.resource, key))}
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
        <Button type="submit" form={formId} size={size} disabled={!key || busy}>
          {busy ? 'Saving…' : 'Save key'}
        </Button>
      </ModalFooter>
    </>
  );
}

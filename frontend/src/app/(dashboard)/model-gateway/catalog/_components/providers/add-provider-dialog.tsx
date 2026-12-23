'use client';

/** @tier 3 — model-gateway-scoped. Promote to src/components/ if a second feature needs this. */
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
  RadioCard,
  RadioGroup,
  Stack,
  Text,
} from '@keelgate/hades';
import { useIsDesktop, brandIcon } from '@keelgate/components';
import type { ProviderStatusWire } from '../../../_services/catalog-server';
import {
  addressProblem,
  PRESET_CHOICES,
  presetTitle,
  providerNameProblem,
  type ProviderPreset,
} from '../../_utils/providers';
import { createProvider, testNewProvider } from '../../_utils/providers-api';
import { TestResultLine, useConnectionTest } from './connection-test';
import { OfferModelsStep, type OfferModelsActions } from './offer-models-step';
import { ProviderApisField } from './provider-apis-field';
import { ProviderKeyField } from './provider-key-field';

interface AddProviderDialogProps extends OfferModelsActions {
  onClose: () => void;
  onCreated: () => void;
}

/**
 * Adds a provider in two steps: its connection, then the models to offer. Mount
 * it only while it is open: closing unmounts it, which drops the typed key.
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
  const [preset, setPreset] = useState<ProviderPreset>('anthropic');
  /** Null until the person types a name; the choice names it until then. */
  const [typedName, setTypedName] = useState<string | null>(null);
  const [apiKey, setApiKey] = useState('');
  const [address, setAddress] = useState('');
  const [apis, setApis] = useState<string[]>([]);
  const [submitted, setSubmitted] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const test = useConnectionTest();
  const formId = useId();

  const name = typedName ?? preset;
  const compatible = preset === 'compatible';
  const problems = {
    name: providerNameProblem(name),
    key: !compatible && !apiKey.trim() ? 'Enter the API key.' : null,
    address: compatible ? addressProblem(address.trim()) : null,
    apis: compatible && apis.length === 0 ? 'Choose at least one API.' : null,
  };

  /** A change of what is sent makes an earlier test answer about something else. */
  function edited<T>(set: (value: T) => void) {
    return (value: T) => {
      set(value);
      setError(null);
      test.reset();
    };
  }

  function choose(next: ProviderPreset) {
    if (next === preset) return;
    setPreset(next);
    // A key belongs to one vendor, so another choice starts without it.
    setApiKey('');
    setSubmitted(false);
    setError(null);
    test.reset();
  }

  const connection = () => ({
    preset,
    ...(apiKey.trim() && { api_key: apiKey.trim() }),
    ...(compatible && { base_url: address.trim(), apis }),
  });

  function handleTest() {
    setSubmitted(true);
    if (problems.key || problems.address || problems.apis) return;
    void test.run(() => testNewProvider(connection()));
  }

  async function handleSave() {
    setSubmitted(true);
    if (saving || Object.values(problems).some(Boolean)) return;
    setSaving(true);
    setError(null);
    const res = await createProvider({
      name,
      ...(!compatible && { display_name: presetTitle(preset) }),
      ...connection(),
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
    setApiKey('');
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
          value={preset}
          onValueChange={(v) => choose(v as ProviderPreset)}
        >
          <Stack gap="snug">
            {PRESET_CHOICES.map((choice) => (
              <RadioCard
                key={choice.value}
                value={choice.value}
                selected={preset === choice.value}
                onSelect={(v) => choose(v as ProviderPreset)}
                icon={brandIcon(choice.value) ?? 'server'}
                title={choice.title}
                description={choice.description}
              />
            ))}
          </Stack>
        </RadioGroup>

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
              <ProviderApisField value={apis} onChange={edited(setApis)} />
              {submitted && problems.apis && <Alert variant="error">{problems.apis}</Alert>}
            </>
          )}

          <ProviderKeyField
            label={compatible ? 'API key (optional)' : 'API key'}
            hint="Stored encrypted. It is never shown again."
            value={apiKey}
            onChange={edited(setApiKey)}
          />
          {submitted && problems.key && <Alert variant="error">{problems.key}</Alert>}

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

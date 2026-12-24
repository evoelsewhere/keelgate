/** @tier 3 — model-gateway-scoped. Promote to src/components/ if a second feature needs this. */
import { Alert, FormField, Input, Stack } from '@keelgate/hades';
import type { ProviderPreset } from '../../_utils/providers';
import type { Credential, CredentialProblems, ServiceAccount } from '../../_utils/cloud-providers';
import { ProviderKeyField } from './provider-key-field';
import { ServiceAccountField } from './service-account-field';

interface CredentialFieldsProps {
  preset: ProviderPreset;
  value: Credential;
  onChange: (next: Partial<Credential>) => void;
  /** Told what a chosen or pasted service account key says about itself. */
  onServiceAccount?: (account: ServiceAccount) => void;
  /** Shown once the person has tried to save. */
  problems?: CredentialProblems;
  /** A new credential that replaces a stored one. */
  replacing?: boolean;
  /** Replaces the line under the API key. */
  keyHint?: string;
  keyOptional?: boolean;
}

const STORED = 'Stored encrypted. It is never shown again.';

/** The credential of a preset, named as the vendor names it. */
export function CredentialFields({
  preset,
  value,
  onChange,
  onServiceAccount,
  problems = {},
  replacing = false,
  keyHint,
  keyOptional = false,
}: CredentialFieldsProps) {
  if (preset === 'bedrock') {
    return (
      <Stack gap="comfortable">
        <FormField
          label={replacing ? 'New access key id' : 'Access key id'}
          {...(problems.accessKeyId && { error: problems.accessKeyId })}
        >
          <Input
            mono
            autoComplete="off"
            spellCheck={false}
            value={value.accessKeyId}
            onChange={(e) => onChange({ accessKeyId: e.target.value })}
          />
        </FormField>
        <FormField
          label={replacing ? 'New secret access key' : 'Secret access key'}
          hint={STORED}
          {...(problems.secretAccessKey && { error: problems.secretAccessKey })}
        >
          <Input
            type="password"
            mono
            autoComplete="off"
            spellCheck={false}
            value={value.secretAccessKey}
            onChange={(e) => onChange({ secretAccessKey: e.target.value })}
          />
        </FormField>
      </Stack>
    );
  }
  if (preset === 'vertexai') {
    return (
      <ServiceAccountField
        label={replacing ? 'New service account key' : 'Service account key'}
        value={value.serviceAccountKey}
        error={problems.serviceAccountKey}
        onChange={(serviceAccountKey, account) => {
          onChange({ serviceAccountKey });
          if (account) onServiceAccount?.(account);
        }}
      />
    );
  }
  const label = replacing ? 'New API key' : 'API key';
  return (
    <>
      <ProviderKeyField
        label={keyOptional ? `${label} (optional)` : label}
        hint={keyHint ?? STORED}
        value={value.apiKey}
        onChange={(apiKey) => onChange({ apiKey })}
      />
      {problems.apiKey && <Alert variant="error">{problems.apiKey}</Alert>}
    </>
  );
}

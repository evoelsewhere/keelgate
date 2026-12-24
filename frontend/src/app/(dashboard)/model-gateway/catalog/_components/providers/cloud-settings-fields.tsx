/** @tier 3 — model-gateway-scoped. Promote to src/components/ if a second feature needs this. */
import { Button, FormField, Input, Stack } from '@keelgate/hades';
import type { ProviderPreset } from '../../_utils/providers';
import type { CloudSettings, SettingsProblems } from '../../_utils/cloud-providers';

interface CloudSettingsFieldsProps {
  preset: ProviderPreset;
  value: CloudSettings;
  onChange: (next: Partial<CloudSettings>) => void;
  /** Shown once the person has tried to save. */
  problems: SettingsProblems;
}

interface SettingProps {
  label: string;
  hint: string;
  placeholder: string;
  value: string;
  onChange: (value: string) => void;
  error?: string | undefined;
  /** Common values, each one press away. */
  suggestions?: string[];
  type?: 'text' | 'url';
}

function Setting({
  label,
  hint,
  placeholder,
  value,
  onChange,
  error,
  suggestions,
  type = 'text',
}: SettingProps) {
  return (
    <Stack gap="snug">
      <FormField label={label} hint={hint} {...(error && { error })}>
        <Input
          type={type}
          mono
          autoComplete="off"
          spellCheck={false}
          placeholder={placeholder}
          value={value}
          onChange={(e) => onChange(e.target.value)}
        />
      </FormField>
      {suggestions && (
        <Stack direction="horizontal" wrap gap="tight" role="group" aria-label="Common values">
          {suggestions.map((s) => (
            <Button
              key={s}
              type="button"
              variant="outline-muted"
              size="sm"
              selected={value === s}
              onClick={() => onChange(s)}
            >
              {s}
            </Button>
          ))}
        </Stack>
      )}
    </Stack>
  );
}

/** What a cloud preset has to know besides its credential. Other presets have nothing here. */
export function CloudSettingsFields({
  preset,
  value,
  onChange,
  problems,
}: CloudSettingsFieldsProps) {
  if (preset === 'bedrock') {
    return (
      <Setting
        label="Region"
        hint="The AWS region that serves your models, such as us-east-1."
        placeholder="us-east-1"
        suggestions={['us-east-1', 'us-west-2', 'eu-central-1', 'ap-southeast-1']}
        value={value.region}
        onChange={(region) => onChange({ region })}
        error={problems.region}
      />
    );
  }
  if (preset === 'vertexai') {
    return (
      <Setting
        label="Location"
        hint="The Google Cloud location that serves your models, such as us-central1."
        placeholder="us-central1"
        suggestions={['us-central1', 'europe-west4', 'global']}
        value={value.location}
        onChange={(location) => onChange({ location })}
        error={problems.location}
      />
    );
  }
  if (preset === 'azure') {
    return (
      <>
        <Setting
          type="url"
          label="Endpoint"
          hint="The address of your Azure resource, from the Azure portal."
          placeholder="https://my-resource.openai.azure.com"
          value={value.endpoint}
          onChange={(endpoint) => onChange({ endpoint })}
          error={problems.endpoint}
        />
        <Setting
          label="API version"
          hint="Change it only if your deployment needs another."
          placeholder="2024-10-21"
          value={value.apiVersion}
          onChange={(apiVersion) => onChange({ apiVersion })}
          error={problems.apiVersion}
        />
      </>
    );
  }
  return null;
}

/** Whether something under More settings needs attention. */
export const hasMoreProblems = (problems: SettingsProblems): boolean =>
  Boolean(
    problems.roleArn ||
    problems.externalId ||
    problems.projectId ||
    problems.anthropicLocation ||
    problems.anthropicEndpoint,
  );

/** The optional settings of a cloud preset, for under More settings. */
export function CloudMoreFields({ preset, value, onChange, problems }: CloudSettingsFieldsProps) {
  if (preset === 'bedrock') {
    return (
      <>
        <Setting
          label="Role to assume (optional)"
          hint="The gateway uses the access key to take this role."
          placeholder="arn:aws:iam::123456789012:role/name"
          value={value.roleArn}
          onChange={(roleArn) => onChange({ roleArn })}
          error={problems.roleArn}
        />
        <Setting
          label="External id (optional)"
          hint="Only if the role asks for one."
          placeholder="external-id"
          value={value.externalId}
          onChange={(externalId) => onChange({ externalId })}
          error={problems.externalId}
        />
      </>
    );
  }
  if (preset === 'vertexai') {
    return (
      <>
        <Setting
          label="Project (optional)"
          hint="Left empty, it is the project of the key."
          placeholder="my-project"
          value={value.projectId}
          onChange={(projectId) => onChange({ projectId })}
          error={problems.projectId}
        />
        <Setting
          label="Location of Claude models (optional)"
          hint="Only if Claude models are served elsewhere, such as us-east5."
          placeholder="us-east5"
          suggestions={['us-east5', 'europe-west1', 'global']}
          value={value.anthropicLocation}
          onChange={(anthropicLocation) => onChange({ anthropicLocation })}
          error={problems.anthropicLocation}
        />
      </>
    );
  }
  if (preset === 'azure') {
    return (
      <Setting
        type="url"
        label="Endpoint of Claude models (optional)"
        hint="Only if Claude models have an endpoint of their own."
        placeholder="https://my-resource.services.ai.azure.com/anthropic"
        value={value.anthropicEndpoint}
        onChange={(anthropicEndpoint) => onChange({ anthropicEndpoint })}
        error={problems.anthropicEndpoint}
      />
    );
  }
  return null;
}

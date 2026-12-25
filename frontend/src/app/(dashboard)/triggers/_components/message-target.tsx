'use client';

/** @tier 3 — triggers-scoped. A trigger that sends a message in place of starting a run: the
 * switch between the two, the fields for where it goes, and the stored target read back. */

import {
  CopyField,
  FormField,
  Grid,
  IconTile,
  Icon,
  Input,
  NativeSelect,
  RadioCard,
  RadioGroup,
  Stack,
  Text,
} from '@keelgate/hades';
import { useIntegrationSummaries } from '@keelgate/components';
import { useBrand } from '@keelgate/theme/brand-provider';
import type { TriggerMessageRow } from '../_types';
import { PlainRow } from './plain-row';
import { PlainToggleRow } from './plain-toggle-row';
import type { MessageDraft } from './trigger-wizard/types';

/** What the text field says for a message, wherever it is edited. */
export const MESSAGE_TEXT = {
  label: 'Text',
  hint: 'What the message says. Leave it empty for the title and the link of what happened. A field you insert is sent as it is, and a comment or a body can hold private text.',
  placeholder: 'Leave empty for the title and the link.',
} as const;

/** Turns a trigger that starts a run into one that sends a message, before it is created. */
export function MessageSwitch({
  checked,
  onChange,
}: {
  checked: boolean;
  onChange: (next: boolean) => void;
}) {
  return (
    <PlainToggleRow
      label="Send a message instead of starting a run"
      description="Posts to Slack or to a web address. No agent runs and no model is called."
      checked={checked}
      onChange={onChange}
    />
  );
}

/** Where a message goes, in one line. */
export function messageDestination(message: TriggerMessageRow): string {
  return message.channel === 'slack'
    ? `Slack channel ${message.slackChannel} with ${message.integration}`
    : `Web address at ${message.urlHost}`;
}

/** The Slack integrations that can post: those with a connection. */
function useSlackIntegrations(): { name: string; label: string }[] {
  return [...useIntegrationSummaries()]
    .filter(([, i]) => i.provider === 'slack' && i.connection !== '')
    .map(([name, i]) => ({ name, label: i.displayName ? `${name} (${i.displayName})` : name }));
}

export function MessageFields({
  value,
  onChange,
  storedHost,
}: {
  value: MessageDraft;
  onChange: (next: MessageDraft) => void;
  /** The host of the stored address, which is kept while the field is empty. */
  storedHost?: string;
}) {
  const { productName } = useBrand();
  const slack = useSlackIntegrations();
  const set = (next: Partial<MessageDraft>) => onChange({ ...value, ...next });
  const choose = (channel: string) => set({ channel: channel === 'webhook' ? 'webhook' : 'slack' });
  // A stored integration that is gone stays visible, so nothing looks chosen that is not.
  const options =
    value.integration === '' || slack.some((s) => s.name === value.integration)
      ? slack
      : [{ name: value.integration, label: value.integration }, ...slack];
  return (
    <Stack gap="relaxed">
      <RadioGroup value={value.channel} onValueChange={choose} aria-label="Where the message goes">
        <Grid cols={{ base: 1, md: 2 }} gap="cozy">
          <RadioCard
            value="slack"
            selected={value.channel === 'slack'}
            onSelect={choose}
            icon="send"
            title="Slack"
            description="A channel your Slack integration can post in."
          />
          <RadioCard
            value="webhook"
            selected={value.channel === 'webhook'}
            onSelect={choose}
            icon="globe"
            title="A web address"
            description="Any service that takes a signed POST over https."
          />
        </Grid>
      </RadioGroup>
      {value.channel === 'slack' ? (
        <Stack gap="comfortable">
          <FormField
            label="Slack integration"
            id="message-integration"
            hint={
              slack.length === 0
                ? 'There is no Slack integration with a connection. Add one under Integrations first.'
                : 'The message is posted as the app of this integration.'
            }
            required
          >
            <NativeSelect
              id="message-integration"
              value={value.integration}
              onChange={(e) => set({ integration: e.target.value })}
            >
              <option value="">Choose an integration</option>
              {options.map((s) => (
                <option key={s.name} value={s.name}>
                  {s.label}
                </option>
              ))}
            </NativeSelect>
          </FormField>
          <FormField
            label="Channel id"
            id="message-channel"
            hint="In Slack, open the channel's details: the id is at the bottom. The app must be in the channel."
            required
          >
            <Input
              id="message-channel"
              mono
              value={value.slackChannel}
              onChange={(e) => set({ slackChannel: e.target.value.trim() })}
              placeholder="C0123ABCD"
              maxLength={31}
            />
          </FormField>
        </Stack>
      ) : (
        <FormField
          label="Address"
          id="message-url"
          hint={`${storedHost === undefined ? '' : `Stored for ${storedHost}. A new address gets a new signing key. `}The address is kept as a secret and never shown again. It must be public: ${productName} does not send into a private network and follows no redirect.`}
          required={storedHost === undefined}
        >
          <Input
            id="message-url"
            type="password"
            autoComplete="off"
            mono
            value={value.url}
            onChange={(e) => set({ url: e.target.value.trim() })}
            placeholder={
              storedHost === undefined ? 'https://' : 'Stored. Enter a new address to replace it.'
            }
            maxLength={2048}
          />
        </FormField>
      )}
    </Stack>
  );
}

/** The stored target of a message trigger. */
export function MessageTargetRow({ message }: { message: TriggerMessageRow }) {
  return (
    <PlainRow
      leading={
        <IconTile tone="accent">
          <Icon name={message.channel === 'slack' ? 'send' : 'globe'} size="xs" label="" />
        </IconTile>
      }
    >
      <Stack gap="none">
        <Text size="supporting" weight="emphasis">
          Sends a message
        </Text>
        <Text size="caption" color="muted">
          {messageDestination(message)}
        </Text>
      </Stack>
    </PlainRow>
  );
}

/** The key that signs the messages to a new address. The API tells it once. */
export function SigningKey({ value }: { value: string }) {
  return (
    <Stack gap="snug">
      <CopyField label="Signing key" value={value} />
      <Text size="caption" color="subtle">
        It is shown once. The receiver checks X-Keelgate-Signature with it: an HMAC-SHA256 over the
        X-Keelgate-Timestamp header, a dot and the body.
      </Text>
    </Stack>
  );
}

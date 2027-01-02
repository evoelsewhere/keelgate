'use client';

/**
 * @tier 3 · triggers-scoped. A new generic webhook source's settings on the
 * source step: how deliveries are verified, where the secret comes from,
 * where the event type and the event id sit, and the optional attribution. The
 * source is created with the trigger.
 */

import { useState } from 'react';
import {
  Button,
  CodeBlock,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  FormField,
  Grid,
  Icon,
  Input,
  RadioCard,
  RadioGroup,
  SectionLabel,
  SegmentedControl,
  Stack,
  Text,
} from '@keelgate/hades';
import { useBrand } from '@keelgate/theme/brand-provider';
import { AttributionFields } from '../../attribution-fields';
import { ALERT_DOCUMENT_EXAMPLE } from '../../../_lib/alert-source';
import {
  attributionFrom,
  attributionHint,
  eventIdLocationNote,
  eventIdNote,
  eventIdReuseNote,
  GENERIC_EVENT_TYPE,
  takesEventId,
  takesPastedSecret,
  VERIFICATION_METHODS,
  type EventIdLocation,
  type EventTypeLocation,
  type GenericSourceDraft,
  type SecretChoice,
  type SignatureEncoding,
  type VerificationMethod,
} from '../../../_lib/generic-source';

interface GenericSourceSetupProps {
  draft: GenericSourceDraft;
  onChange: (next: GenericSourceDraft) => void;
  /** The pasted secret, held apart from the draft so it never reaches review rows. */
  secret: string;
  onSecretChange: (secret: string) => void;
  /** An alert source: the document says the event type and what the run page shows. */
  alert?: boolean;
}

const EVENT_LOCATIONS: { value: EventTypeLocation; label: string }[] = [
  { value: 'none', label: 'None' },
  { value: 'header', label: 'Header' },
  { value: 'path', label: 'Payload field' },
];

// The field of the body comes first: it is the one a signature covers.
const EVENT_ID_LOCATIONS: { value: EventIdLocation; label: string }[] = [
  { value: 'none', label: 'None' },
  { value: 'path', label: 'Payload field' },
  { value: 'header', label: 'Header' },
];

export function GenericSourceSetup({
  draft,
  onChange,
  secret,
  onSecretChange,
  alert = false,
}: GenericSourceSetupProps) {
  const { productName } = useBrand();
  const set = (next: Partial<GenericSourceDraft>) => onChange({ ...draft, ...next });
  // Opens on its own after stepping back to a draft with attribution, or one that blocks Create.
  const [attributionOpen, setAttributionOpen] = useState(
    Object.keys(attributionFrom(draft.attribution)).length > 0 ||
      attributionHint(draft.attribution) !== undefined,
  );
  // Standard Webhooks names each event by its signed webhook-id, so a leftover
  // event id would be refused by the API.
  const chooseMethod = (v: string) => {
    const method = v as VerificationMethod;
    if (!takesEventId(method)) {
      set({ method, eventIdLocation: 'none', eventIdKey: '' });
      return;
    }
    const opened = method === 'google_id_token' && draft.eventIdLocation === 'none';
    const leftEmpty =
      draft.method === 'google_id_token' && method !== draft.method && !draft.eventIdKey;
    set({
      method,
      ...(opened && { eventIdLocation: 'path' }),
      ...(leftEmpty && { eventIdLocation: 'none' }),
    });
  };
  const signedToken = draft.method === 'google_id_token';
  const eventIdLocations = signedToken
    ? EVENT_ID_LOCATIONS.filter((o) => o.value !== 'none')
    : EVENT_ID_LOCATIONS;

  return (
    <Stack gap="cozy">
      <Stack gap="snug">
        <SectionLabel>Verification</SectionLabel>
        <RadioGroup value={draft.method} onValueChange={chooseMethod} aria-label="Verification">
          <Grid cols={{ base: 1, sm: 2 }} gap="cozy">
            {VERIFICATION_METHODS.map((m) => (
              <RadioCard
                key={m.value}
                value={m.value}
                selected={draft.method === m.value}
                onSelect={chooseMethod}
                title={m.title}
                description={m.description}
              />
            ))}
          </Grid>
        </RadioGroup>
      </Stack>

      {draft.method === 'hmac_sha256' && (
        <Grid cols={{ base: 1, sm: 2, md: 3 }} gap="cozy">
          <FormField
            label="Signature header"
            id="wizard-generic-header"
            hint="May hold several, separated by commas."
            required
          >
            <Input
              id="wizard-generic-header"
              mono
              value={draft.header}
              onChange={(e) => set({ header: e.target.value })}
              placeholder="X-Signature"
              maxLength={128}
            />
          </FormField>
          <FormField label="Prefix" id="wizard-generic-prefix" hint="Stripped before decoding.">
            <Input
              id="wizard-generic-prefix"
              mono
              value={draft.prefix}
              onChange={(e) => set({ prefix: e.target.value })}
              placeholder="sha256="
              maxLength={32}
            />
          </FormField>
          <FormField label="Encoding" id="wizard-generic-encoding">
            <SegmentedControl
              id="wizard-generic-encoding"
              aria-label="Encoding"
              value={draft.encoding}
              onChange={(v) => set({ encoding: v as SignatureEncoding })}
              options={[
                { value: 'hex', label: 'Hex' },
                { value: 'base64', label: 'Base64' },
              ]}
            />
          </FormField>
        </Grid>
      )}

      {draft.method === 'hmac_sha256' && (
        <Stack gap="snug">
          <Stack gap="tight">
            <SectionLabel>Signed timestamp</SectionLabel>
            <Text size="caption" color="subtle">
              Some senders sign the time with the body, so that an old request is refused after five
              minutes.
            </Text>
          </Stack>
          <SegmentedControl
            aria-label="Signed timestamp"
            value={draft.signsTimestamp ? 'header' : 'none'}
            onChange={(v) => set({ signsTimestamp: v === 'header' })}
            options={[
              { value: 'none', label: 'None' },
              { value: 'header', label: 'In a header' },
            ]}
          />
          {draft.signsTimestamp && (
            <Grid cols={{ base: 1, sm: 2 }} gap="cozy">
              <FormField
                label="Timestamp header"
                id="wizard-generic-timestamp"
                hint="Unix seconds, milliseconds or RFC 3339."
                required
              >
                <Input
                  id="wizard-generic-timestamp"
                  mono
                  value={draft.timestampHeader}
                  onChange={(e) => set({ timestampHeader: e.target.value })}
                  placeholder="X-Timestamp"
                  maxLength={128}
                />
              </FormField>
              <FormField
                label="Signed text"
                id="wizard-generic-signed-text"
                hint="What the sender signs, as its documentation gives it."
                required
              >
                <Input
                  id="wizard-generic-signed-text"
                  mono
                  value={draft.signedText}
                  onChange={(e) => set({ signedText: e.target.value })}
                  placeholder="{timestamp}:{body}"
                  maxLength={64}
                />
              </FormField>
            </Grid>
          )}
        </Stack>
      )}

      {draft.method === 'bearer' && (
        <Grid cols={{ base: 1, sm: 2 }} gap="cozy">
          <FormField
            label="Token header"
            id="wizard-generic-token-header"
            hint="Leave both empty for Authorization: Bearer."
          >
            <Input
              id="wizard-generic-token-header"
              mono
              value={draft.tokenHeader}
              onChange={(e) => set({ tokenHeader: e.target.value })}
              placeholder="Authorization"
              maxLength={128}
            />
          </FormField>
          <FormField
            label="Token prefix"
            id="wizard-generic-token-prefix"
            hint="Text before the token, with its space."
          >
            <Input
              id="wizard-generic-token-prefix"
              mono
              value={draft.tokenPrefix}
              onChange={(e) => set({ tokenPrefix: e.target.value })}
              placeholder={draft.tokenHeader.trim() === '' ? 'Bearer ' : ''}
              maxLength={32}
            />
          </FormField>
        </Grid>
      )}

      {draft.method === 'basic' && (
        <FormField
          label="User name"
          id="wizard-generic-username"
          hint="The name your sender logs in with. A sender that waits to be asked for a password does not work."
          required
        >
          <Input
            id="wizard-generic-username"
            mono
            autoComplete="off"
            value={draft.username}
            onChange={(e) => set({ username: e.target.value })}
            placeholder="keelgate-hook"
            maxLength={128}
          />
        </FormField>
      )}

      {signedToken && (
        <Grid cols={{ base: 1, sm: 2 }} gap="cozy">
          <FormField
            label="Audience"
            id="wizard-generic-audience"
            hint="Set your sender to the same value. A Pub/Sub push with none sends its endpoint address."
            required
          >
            <Input
              id="wizard-generic-audience"
              mono
              autoComplete="off"
              value={draft.audience}
              onChange={(e) => set({ audience: e.target.value })}
              placeholder="orders-events"
            />
          </FormField>
          <FormField
            label="Service account"
            id="wizard-generic-service-account"
            hint="The account your sender signs its tokens as."
            required
          >
            <Input
              id="wizard-generic-service-account"
              mono
              autoComplete="off"
              value={draft.serviceAccount}
              onChange={(e) => set({ serviceAccount: e.target.value })}
              placeholder="push@my-project.iam.gserviceaccount.com"
            />
          </FormField>
        </Grid>
      )}

      {takesPastedSecret(draft.method) && (
        <Stack gap="snug">
          <SectionLabel>Signing secret</SectionLabel>
          <SegmentedControl
            aria-label="Signing secret"
            value={draft.secretChoice}
            onChange={(v) => set({ secretChoice: v as SecretChoice })}
            options={[
              { value: 'generate', label: `${productName} generates it` },
              { value: 'paste', label: "Paste the sender's secret" },
            ]}
          />
          {draft.secretChoice === 'paste' ? (
            <FormField
              label="Secret"
              id="wizard-generic-secret"
              required
              hint={
                draft.method === 'standard_webhooks'
                  ? 'Base64, with or without the whsec_ prefix. It is stored and never shown back.'
                  : 'It is stored and never shown back.'
              }
            >
              <Input
                id="wizard-generic-secret"
                type="password"
                autoComplete="off"
                mono
                value={secret}
                onChange={(e) => onSecretChange(e.target.value)}
                placeholder="The secret your sender issued"
                maxLength={256}
              />
            </FormField>
          ) : (
            <Text size="caption" color="subtle">
              Shown once, after the trigger is created. Give it to your sender then.
            </Text>
          )}
        </Stack>
      )}
      {(draft.method === 'bearer' || draft.method === 'basic') && (
        <Text size="caption" color="subtle">
          {productName} generates the {draft.method === 'bearer' ? 'token' : 'password'} and shows
          it once, after the trigger is created.
        </Text>
      )}

      {alert && (
        <Stack gap="snug">
          <Stack gap="tight">
            <SectionLabel>What the tool sends</SectionLabel>
            <Text size="caption" color="subtle">
              Set this as the payload of the webhook in your tool, with its own variables as the
              values. status is firing, acknowledged or resolved. status, key and title are
              required. A severity such as critical, warning or P2 is understood; another word is
              kept and leaves the severity empty.
            </Text>
          </Stack>
          <CodeBlock text={ALERT_DOCUMENT_EXAMPLE} language="json" density="compact" wrap />
        </Stack>
      )}

      {!alert && (
        <Stack gap="snug">
          <Stack gap="tight">
            <SectionLabel>Event type location</SectionLabel>
            <Text size="caption" color="subtle">
              Where the sender puts the event type. Without one, every delivery has the event type{' '}
              {GENERIC_EVENT_TYPE}.
            </Text>
          </Stack>
          <SegmentedControl
            aria-label="Event type location"
            value={draft.eventLocation}
            onChange={(v) => set({ eventLocation: v as EventTypeLocation, eventKey: '' })}
            options={EVENT_LOCATIONS}
          />
          {draft.eventLocation !== 'none' && (
            <Input
              mono
              aria-label={
                draft.eventLocation === 'header' ? 'Event type header' : 'Event type field'
              }
              value={draft.eventKey}
              onChange={(e) => set({ eventKey: e.target.value })}
              placeholder={draft.eventLocation === 'header' ? 'X-Event-Key' : 'type'}
              maxLength={128}
            />
          )}
        </Stack>
      )}

      {draft.method !== '' && takesEventId(draft.method) && (
        <Stack gap="snug">
          <Stack gap="tight">
            <SectionLabel>Event id location</SectionLabel>
            <Text size="caption" color="subtle">
              Where the sender puts the id that names each event, such as id or X-Webhook-Id.{' '}
              {eventIdNote(draft)}
            </Text>
          </Stack>
          <SegmentedControl
            aria-label="Event id location"
            value={draft.eventIdLocation}
            onChange={(v) => set({ eventIdLocation: v as EventIdLocation, eventIdKey: '' })}
            options={eventIdLocations}
          />
          {draft.eventIdLocation !== 'none' && (
            <Input
              mono
              aria-label={draft.eventIdLocation === 'header' ? 'Event id header' : 'Event id field'}
              value={draft.eventIdKey}
              onChange={(e) => set({ eventIdKey: e.target.value })}
              placeholder={
                draft.eventIdLocation === 'header'
                  ? 'X-Webhook-Id'
                  : signedToken
                    ? 'message.messageId'
                    : 'id'
              }
              maxLength={128}
            />
          )}
          {eventIdReuseNote(draft.eventIdLocation) !== undefined && (
            <Text size="caption" color="subtle">
              {eventIdReuseNote(draft.eventIdLocation)}
            </Text>
          )}
          {eventIdLocationNote(draft.eventIdLocation, draft.method) !== undefined && (
            <Text size="caption" color="subtle">
              {eventIdLocationNote(draft.eventIdLocation, draft.method)}
            </Text>
          )}
        </Stack>
      )}

      {!alert && (
        <Collapsible open={attributionOpen} onOpenChange={setAttributionOpen}>
          <Stack gap="snug">
            <Stack direction="horizontal">
              <CollapsibleTrigger asChild>
                <Button variant="ghost" size="xs">
                  <Icon name={attributionOpen ? 'chevron-down' : 'chevron-right'} size="2xs" />
                  Attribution (optional)
                </Button>
              </CollapsibleTrigger>
            </Stack>
            <Text size="caption" color="subtle">
              Links and an event summary on each run this source starts or joins.
            </Text>
            <CollapsibleContent>
              <AttributionFields
                value={draft.attribution}
                onChange={(attribution) => set({ attribution })}
              />
            </CollapsibleContent>
          </Stack>
        </Collapsible>
      )}
    </Stack>
  );
}

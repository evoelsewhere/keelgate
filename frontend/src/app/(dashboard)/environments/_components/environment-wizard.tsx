'use client';

/** @tier 3 — environments-scoped. Create/edit wizard for an environment. Create starts
 * from an image or a copy of an environment and names it on the review; edit starts on
 * the name. Both pass through the sandbox image and size, and the access. */

import { useCallback, useEffect, useState } from 'react';
import {
  Alert,
  FactList,
  FormField,
  Input,
  RadioGroup,
  RadioGroupItem,
  SectionHeading,
  SectionLabel,
  Stack,
  Text,
  Textarea,
  TooltipProvider,
  Wizard,
} from '@keelgate/hades';
import type {
  ConnectionCatalogEntry,
  Connector,
  EffectiveAccess,
  EnvironmentRequest,
  EnvironmentSizes,
  SandboxImage,
} from '@keelgate/shared/api';
import { ConnectionCards, OptionRow } from '@keelgate/components';
import { BASE_IMAGE_NAME, imageProblem, slugProblem } from '@keelgate/lib/environments';
import { deriveSlug, slugInput } from '@keelgate/lib/slug';
import {
  createEnvironment,
  previewEnvironmentAccess,
  updateEnvironment,
} from '../_services/environments-api';
import type { EnvironmentRow } from '../_types';
import { opensAnyHost, sizeWords } from '../_lib/environment-words';
import { EgressHostsEditor } from './egress-hosts-editor';
import { ANY_HOST_WARNING, ReachList, reachSentence } from './environment-reach-list';
import { sizeChoiceFor, sizeInvalid, sizeRequest, type SizeChoice } from './environment-size';
import { ImageChoice, SANDBOX_INTRO, SizeOptions } from './sandbox-step';

interface EnvironmentWizardProps {
  /** When set, the wizard edits this environment; otherwise it creates a new one. */
  environment: EnvironmentRow | null;
  /** The tenant's environments, offered for copying. */
  environments: EnvironmentRow[];
  connections: ConnectionCatalogEntry[];
  /** Registered sandbox images, or null when the list did not load. */
  images: SandboxImage[] | null;
  /** The platform's default and maximum sizes, or null when they did not load. */
  sizes: EnvironmentSizes | null;
  onClose: () => void;
  onSaved: () => void;
}

const STEPS = [
  { id: 'start', title: 'Start', sub: 'Choose a starting point' },
  { id: 'sandbox', title: 'Sandbox', sub: 'Choose an image and size' },
  { id: 'access', title: 'Access', sub: 'Choose what agents can reach' },
  { id: 'review', title: 'Review', sub: 'Name it and check what it opens' },
];

// An existing environment has nothing to start from, so its first step is the name.
const EDIT_STEPS = [
  { id: 'identity', title: 'Identity', sub: 'Name and description' },
  ...STEPS.slice(1),
];

const START = 0;
const SANDBOX = 1;
const ACCESS = 2;
const REVIEW = 3;

type StartFrom = 'image' | 'copy';

/** A readable name from an image name: drop the org prefix, keep the rest. acme-go becomes Go. */
export function nameFromImage(image: string): string {
  const rest = image.includes('-') ? image.slice(image.indexOf('-') + 1) : image;
  const words = rest.replace(/-/g, ' ');
  return words.charAt(0).toUpperCase() + words.slice(1);
}

/** The step that owns the field an API validation error names; anything else stays on review. */
export function stepForError(message: string, isEdit: boolean): number {
  if (/: (connectivity|connector) /.test(message)) return ACCESS;
  if (/: (size\.|sandbox[ _]image)/.test(message)) return SANDBOX;
  // The name is on the first step of an edit, and on the review of a new environment.
  if (/name|slug/.test(message)) return isEdit ? START : REVIEW;
  return REVIEW;
}

export function EnvironmentWizard({
  environment,
  environments,
  connections,
  images,
  sizes,
  onClose,
  onSaved,
}: EnvironmentWizardProps) {
  const isEdit = environment !== null;

  const [step, setStep] = useState(START);
  // Edit opens with every step reachable: an existing environment has every field filled.
  const [maxVisited, setMaxVisited] = useState(isEdit ? REVIEW : START);
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState<{ step: number; message: string } | null>(null);

  const [image, setImage] = useState(environment?.sandboxImage ?? BASE_IMAGE_NAME);
  const [size, setSize] = useState<SizeChoice | null>(() =>
    sizes ? sizeChoiceFor(environment?.size, sizes) : null,
  );
  const [egressHosts, setEgressHosts] = useState<string[]>(environment?.egressHosts ?? []);
  const [connectors, setConnectors] = useState<Connector[]>(environment?.connectors ?? []);

  const [start, setStart] = useState<StartFrom>('image');
  const [copyFrom, setCopyFrom] = useState('');

  // The name and description follow the image until someone types in them.
  const imageInfo = images?.find((i) => i.name === image);
  const [nameTyped, setNameTyped] = useState(environment?.name);
  const [descriptionTyped, setDescriptionTyped] = useState(environment?.description);
  const name = nameTyped ?? nameFromImage(image);
  const description = descriptionTyped ?? imageInfo?.description ?? '';
  // As in the agent builder, the slug follows the name until someone types in it.
  const [slugTyped, setSlugTyped] = useState<string | undefined>(environment?.slug);
  const slug = slugTyped ?? deriveSlug(name);

  // Copying an environment fills everything it has.
  const copyEnvironment = (id: string) => {
    const env = environments.find((e) => e.id === id);
    if (!env) return;
    setCopyFrom(id);
    setNameTyped(`${env.name} copy`);
    setSlugTyped(undefined);
    setDescriptionTyped(env.description);
    setImage(env.sandboxImage);
    if (sizes) setSize(sizeChoiceFor(env.size, sizes));
    setEgressHosts(env.egressHosts);
    setConnectors(env.connectors);
  };

  // Going back to an image drops what a copy filled in.
  const chooseStart = (next: StartFrom) => {
    setStart(next);
    if (next === 'copy' || copyFrom === '') return;
    setCopyFrom('');
    setNameTyped(undefined);
    setSlugTyped(undefined);
    setDescriptionTyped(undefined);
    setImage(BASE_IMAGE_NAME);
    if (sizes) setSize(sizeChoiceFor(undefined, sizes));
    setEgressHosts([]);
    setConnectors([]);
  };

  // Debounced so typing in the hosts editor doesn't spam the preview endpoint.
  const [access, setAccess] = useState<EffectiveAccess | null>(null);
  const [accessError, setAccessError] = useState<string | null>(null);
  useEffect(() => {
    const timer = setTimeout(() => {
      void previewEnvironmentAccess({ egressHosts, connectors }).then((result) => {
        setAccess(result.access);
        setAccessError(result.error);
      });
    }, 400);
    return () => clearTimeout(timer);
  }, [egressHosts, connectors]);

  const problem = imageProblem(image, images);
  const nameMissing = !name.trim();
  // A saved slug is locked, and one that predates the slug rule stays valid.
  const slugError = isEdit ? null : slugProblem(slug);
  const badSize = size !== null && sizes !== null && sizeInvalid(size, sizes);

  const identityHint = nameMissing
    ? 'Enter a name before you continue.'
    : slugError
      ? 'Fix the slug before you continue.'
      : undefined;
  const copyMissing = !isEdit && start === 'copy' && copyFrom === '';
  const sandboxHint = problem
    ? 'Choose a valid image.'
    : badSize
      ? 'Fix the size before you continue.'
      : undefined;
  const copyHint = copyMissing ? 'Choose an environment to copy.' : undefined;
  const hints: (string | undefined)[] = [
    isEdit ? identityHint : copyHint,
    sandboxHint,
    undefined,
    identityHint ?? copyHint ?? sandboxHint,
  ];
  const hint = hints[step];

  const goTo = useCallback(
    (target: number) => {
      if (submitting) return;
      setStep(target);
      setMaxVisited((m) => Math.max(m, target));
      setSubmitError(null);
    },
    [submitting],
  );

  const handleSubmit = useCallback(async () => {
    setSubmitting(true);
    setSubmitError(null);
    const payload: EnvironmentRequest = {
      slug,
      name: name.trim(),
      description: description.trim(),
      sandbox_image: image,
      // Without the size limits the wizard keeps the saved or copied size, or the platform default.
      size:
        size && sizes
          ? sizeRequest(size, sizes)
          : (environment?.size ??
            environments.find((e) => e.id === copyFrom)?.size ?? { cpu: '', memory: '', disk: '' }),
      egress_hosts: egressHosts,
      connectors,
    };
    const result = isEdit
      ? await updateEnvironment(environment.id, payload)
      : await createEnvironment(payload);
    setSubmitting(false);
    if (result.error) {
      const target = stepForError(result.error, isEdit);
      setStep(target);
      setSubmitError({ step: target, message: result.error });
      return;
    }
    onSaved();
  }, [
    slug,
    name,
    description,
    image,
    size,
    sizes,
    egressHosts,
    connectors,
    isEdit,
    environment,
    environments,
    copyFrom,
    onSaved,
  ]);

  const errorAlert =
    submitError && submitError.step === step ? (
      <Alert variant="error">{submitError.message}</Alert>
    ) : null;

  const identityFields = (
    <Stack gap="comfortable">
      <FormField
        id="environment-name"
        label="Name"
        required
        error={nameTyped !== undefined && nameMissing ? 'Enter a name.' : undefined}
      >
        <Input
          id="environment-name"
          value={name}
          onChange={(e) => setNameTyped(e.target.value)}
          placeholder="Go services"
          maxLength={128}
          hasError={nameTyped !== undefined && nameMissing}
        />
      </FormField>
      <FormField
        id="environment-slug"
        label="Slug"
        required
        hint={isEdit ? 'Agents select the environment by its slug. It cannot change.' : undefined}
        error={slugError && !nameMissing ? slugError : undefined}
      >
        <Input
          id="environment-slug"
          mono
          value={slug}
          readOnly={isEdit}
          onChange={(e) => {
            if (!isEdit) setSlugTyped(slugInput(e.target.value));
          }}
          placeholder="go-services"
          hasError={slugError !== null && !nameMissing}
        />
      </FormField>
      <FormField
        id="environment-description"
        label="Description"
        hint="Optional. Agents read this to choose an environment: name the repositories or tasks it is for."
      >
        <Textarea
          id="environment-description"
          value={description}
          onChange={(e) => setDescriptionTyped(e.target.value)}
          placeholder="Go services with buf and golangci-lint."
          rows={2}
        />
      </FormField>
    </Stack>
  );

  const startOption = (value: StartFrom, title: string, detail: string) => (
    <OptionRow
      control={<RadioGroupItem value={value} aria-label={title} />}
      title={title}
      detail={detail}
      selected={start === value}
      onSelect={() => chooseStart(value)}
    />
  );

  const copyList =
    environments.length === 0 ? (
      <Text size="caption" color="muted">
        There are no environments to copy yet.
      </Text>
    ) : (
      <Stack gap="snug">
        <SectionLabel>Environment to copy</SectionLabel>
        <RadioGroup
          value={copyFrom}
          onValueChange={copyEnvironment}
          aria-label="Environment to copy"
        >
          <Stack gap="snug">
            {environments.map((env) => (
              <OptionRow
                key={env.id}
                control={<RadioGroupItem value={env.id} aria-label={env.name} />}
                title={env.name}
                detail={[env.sandboxImage, sizeWords(env.size)].filter(Boolean).join(', ')}
                selected={copyFrom === env.id}
                onSelect={() => copyEnvironment(env.id)}
              />
            ))}
          </Stack>
        </RadioGroup>
      </Stack>
    );

  // What the draft can reach, with the hosts its connections open once the preview answers.
  const reachable = access && !accessError ? access.hosts : egressHosts;
  const anyHost = opensAnyHost(egressHosts);

  const body = (() => {
    switch (step) {
      case START:
        return isEdit ? (
          <SectionHeading title="Identity">
            {errorAlert}
            {identityFields}
          </SectionHeading>
        ) : (
          <SectionHeading title="Start" description="Start new, or from a copy.">
            {errorAlert}
            <RadioGroup
              value={start}
              onValueChange={(v) => chooseStart(v as StartFrom)}
              aria-label="Start from"
            >
              <Stack gap="snug">
                {startOption(
                  'image',
                  'Start from an image',
                  'Choose a sandbox image and set up the rest yourself.',
                )}
                {startOption(
                  'copy',
                  'Copy an environment',
                  "Reuse an environment's image, size and access, then change what you need.",
                )}
              </Stack>
            </RadioGroup>
            {start === 'copy' && copyList}
          </SectionHeading>
        );
      case SANDBOX:
        return (
          <SectionHeading title="Sandbox" description={SANDBOX_INTRO}>
            {errorAlert}
            <ImageChoice images={images} value={image} onChange={setImage} />
            {size && sizes ? (
              <SizeOptions sizes={sizes} value={size} onChange={setSize} />
            ) : (
              <Text size="caption" color="muted">
                Could not load the size limits. They are checked when you save.
              </Text>
            )}
          </SectionHeading>
        );
      case ACCESS:
        return (
          <SectionHeading
            title="Access"
            description="Choose the hosts and connections agents can reach from this environment."
          >
            {errorAlert}
            {anyHost ? (
              <Alert variant="warning">{ANY_HOST_WARNING}</Alert>
            ) : (
              <Text size="supporting" role="status">
                {reachSentence(egressHosts.length, connectors.length)}
              </Text>
            )}
            <Stack gap="snug">
              <SectionLabel>Hosts</SectionLabel>
              <EgressHostsEditor value={egressHosts} onChange={setEgressHosts} />
            </Stack>
            <Stack gap="snug">
              <SectionLabel>Connections</SectionLabel>
              <ConnectionCards
                available={connections}
                value={connectors}
                onChange={setConnectors}
              />
            </Stack>
          </SectionHeading>
        );
      default:
        return (
          <SectionHeading
            title="Review"
            description={
              isEdit
                ? 'Check the details below, then save your changes.'
                : 'Name the environment, check what it opens, then create it.'
            }
          >
            {errorAlert}
            {!isEdit && identityFields}
            <FactList
              facts={[
                ...(isEdit
                  ? [
                      { label: 'Name', value: name.trim() || 'Not set' },
                      { label: 'Slug', value: slug || 'Not set', mono: true },
                      { label: 'Description', value: description.trim() || 'None' },
                    ]
                  : []),
                { label: 'Sandbox image', value: image, mono: true },
                {
                  label: 'Size',
                  value:
                    size && sizes
                      ? sizeWords(sizeRequest(size, sizes)) || 'Platform default'
                      : 'Platform default',
                },
              ]}
            />
            {accessError && (
              <Text size="caption" color="muted">
                Could not check which hosts the connections open.
              </Text>
            )}
            <ReachList hosts={anyHost ? egressHosts : reachable} connectors={connectors} />
          </SectionHeading>
        );
    }
  })();

  return (
    <Wizard
      open
      onClose={submitting ? () => undefined : onClose}
      icon="layers"
      title={isEdit ? 'Edit environment' : 'New environment'}
      subtitle={environment?.name}
      hint={hint}
      rail={
        <Wizard.Rail
          label={isEdit ? 'Edit environment' : 'Create environment'}
          steps={isEdit ? EDIT_STEPS : STEPS}
          current={step}
          maxVisited={maxVisited}
          onGoTo={goTo}
        />
      }
      footer={
        <Wizard.Footer
          step={step}
          totalSteps={STEPS.length}
          onBack={step > START ? () => goTo(step - 1) : undefined}
          onNext={() => goTo(step + 1)}
          nextDisabled={hint !== undefined}
          onSubmit={step === REVIEW ? () => void handleSubmit() : undefined}
          submitLabel={isEdit ? 'Save changes' : 'Create environment'}
          pending={submitting}
          pendingLabel={isEdit ? 'Saving…' : 'Creating…'}
        />
      }
    >
      <Stack grow overflowY="auto" padding="loose">
        <TooltipProvider>
          <Stack gap="relaxed" style={{ width: '100%', maxWidth: '40rem', margin: '0 auto' }}>
            {body}
          </Stack>
        </TooltipProvider>
      </Stack>
    </Wizard>
  );
}

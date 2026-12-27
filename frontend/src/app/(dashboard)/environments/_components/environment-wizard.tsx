'use client';

/** @tier 3 — environments-scoped. Create/edit wizard for an environment. Create starts blank,
 * from a template or as a copy; edit starts on the name. Both pass through the image, software,
 * size, access and setup, and end on a review. A save replaces the whole environment, so every
 * field the form holds is sent. */

import { useCallback, useEffect, useState } from 'react';
import {
  Alert,
  FactList,
  FormField,
  Input,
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
  EnvironmentSizeReport,
  EnvironmentVariable,
  SandboxImage,
  SoftwareCatalog,
  SoftwareSelection,
  SoftwareTemplate,
} from '@keelgate/shared/api';
import { ConnectionCards, SoftwareChips, softwareName } from '@keelgate/components';
import { BASE_IMAGE_NAME, imageProblem, slugProblem, sizeLabel } from '@keelgate/lib/environments';
import { connectorProblem } from '@keelgate/lib/connectors';
import { deriveSlug, slugInput } from '@keelgate/lib/slug';
import {
  createEnvironment,
  previewEnvironmentAccess,
  updateEnvironment,
} from '../_services/environments-api';
import type { EnvironmentRow } from '../_types';
import { opensAnyHost } from '../_lib/environment-words';
import { EgressHostsEditor } from './egress-hosts-editor';
import { ANY_HOST_WARNING, ReachList, reachSentence } from './environment-reach-list';
import {
  sizeChoiceFor,
  sizeInvalid,
  sizeRequest,
  templatePreset,
  type PresetName,
  type SizeChoice,
} from './environment-size';
import { ImageChoice, SANDBOX_INTRO } from './sandbox-step';
import { SoftwareStep } from './software-step';
import { SizeStep } from './size-step';
import { SetupStep } from './setup-step';
import { StartStep, templateChoice, type StartChoice } from './start-step';
import { AgentGuide } from './agent-guide';
import {
  SuggestFromRepository,
  type RepositorySuggestion,
} from './suggest/suggest-from-repository';
import {
  currentVersions,
  entryOf,
  guidePreview,
  sameSelection,
  softwareBytes,
  softwareInvalid,
} from '../_lib/software-rules';

interface EnvironmentWizardProps {
  /** When set, the wizard edits this environment; otherwise it creates a new one. */
  environment: EnvironmentRow | null;
  /** The tenant's environments, offered for copying. */
  environments: EnvironmentRow[];
  /** The connection catalog, or null when it did not load. */
  connections: ConnectionCatalogEntry[] | null;
  /** Registered sandbox images, or null when the list did not load. */
  images: SandboxImage[] | null;
  /** The sizes, presets and server figures, or null when they did not load. */
  sizes: EnvironmentSizeReport | null;
  /** The software catalogue and templates, or null when they did not load. */
  catalog: SoftwareCatalog | null;
  /** The step an edit opens on. */
  initialStep?: 'name' | 'software' | 'size';
  /** A preset the edit starts with, from a suggestion. */
  initialPreset?: PresetName | undefined;
  /** Whether the person may change platform settings. */
  mayChangeSettings?: boolean;
  onClose: () => void;
  onSaved: () => void;
}

const STEPS = [
  { id: 'start', title: 'Start' },
  { id: 'image', title: 'Image' },
  { id: 'software', title: 'Software' },
  { id: 'size', title: 'Size' },
  { id: 'access', title: 'Access' },
  { id: 'setup', title: 'Setup' },
  { id: 'review', title: 'Review' },
];

// An existing environment has nothing to start from, so its first step is the name.
const EDIT_STEPS = [{ id: 'identity', title: 'Identity' }, ...STEPS.slice(1)];

const START = 0;
const IMAGE = 1;
const SOFTWARE = 2;
const SIZE = 3;
const ACCESS = 4;
const SETUP = 5;
const REVIEW = 6;

/** The width of each step's content. Software has a summary beside its list. */
const WIDTH: Record<number, string> = { [START]: '46rem', [SOFTWARE]: '64rem', [SIZE]: '46rem' };

/** A readable name from an image name: drop the org prefix, keep the rest. acme-go becomes Go. */
export function nameFromImage(image: string): string {
  const rest = image.includes('-') ? image.slice(image.indexOf('-') + 1) : image;
  const words = rest.replace(/-/g, ' ');
  return words.charAt(0).toUpperCase() + words.slice(1);
}

/** The step that owns the field an API validation error names; anything else stays on review. */
export function stepForError(message: string, isEdit: boolean): number {
  if (/two services need one port|two entries set one variable/.test(message)) return SOFTWARE;
  if (/unknown software|chosen twice|is turned off|has no version/.test(message)) return SOFTWARE;
  if (/invalid software memory|: Needs |: size\./.test(message)) return SIZE;
  if (
    /: (variable |"[^"]*" is not a variable name|an environment has at most \d+ var)/.test(message)
  )
    return SETUP;
  if (/setup script/.test(message)) return SETUP;
  if (/: (connectivity|connector) /.test(message)) return ACCESS;
  if (/: sandbox[ _]image/.test(message)) return IMAGE;
  // The name is on the first step of an edit, and on the review of a new environment.
  if (/name|slug/.test(message)) return isEdit ? START : REVIEW;
  return REVIEW;
}

/** The variable a refusal names, or null. */
export function refusedVariable(message: string): string | null {
  const match = /: (?:variable (\S+) |"([^"]*)" is not a variable name)/.exec(message);
  return match?.[1] ?? match?.[2] ?? null;
}

/** The API's words without the prefix every refusal of an environment has. */
const plain = (message: string) => {
  const text = message.replace(/^invalid environment: /, '');
  return text.charAt(0).toUpperCase() + text.slice(1);
};

export function EnvironmentWizard({
  environment,
  environments,
  connections,
  images,
  sizes,
  catalog,
  initialStep = 'name',
  initialPreset,
  mayChangeSettings = false,
  onClose,
  onSaved,
}: EnvironmentWizardProps) {
  const isEdit = environment !== null;

  const [step, setStep] = useState(
    !isEdit ? START : initialStep === 'software' ? SOFTWARE : initialStep === 'size' ? SIZE : START,
  );
  // Edit opens with every step reachable: an existing environment has every field filled.
  const [maxVisited, setMaxVisited] = useState(isEdit ? REVIEW : START);
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState<{ step: number; message: string } | null>(null);

  const [image, setImage] = useState(environment?.sandboxImage ?? BASE_IMAGE_NAME);
  const [size, setSize] = useState<SizeChoice | null>(() => {
    if (!sizes) return null;
    const saved = sizeChoiceFor(environment?.size, sizes);
    return initialPreset ? { ...saved, preset: initialPreset } : saved;
  });
  const [egressHosts, setEgressHosts] = useState<string[]>(environment?.egressHosts ?? []);
  const [hostDraft, setHostDraft] = useState('');
  const [connectors, setConnectors] = useState<Connector[]>(environment?.connectors ?? []);
  const [software, setSoftware] = useState<SoftwareSelection[]>(() =>
    currentVersions(environment?.software ?? [], catalog),
  );
  const [variables, setVariables] = useState<EnvironmentVariable[]>(environment?.variables ?? []);
  const [script, setScript] = useState(environment?.setupScript ?? '');

  const [start, setStart] = useState<StartChoice>('blank');
  const [copyFrom, setCopyFrom] = useState('');
  const template = catalog?.templates.find((t) => templateChoice(t.name) === start);
  const bytes = softwareBytes(software, catalog);

  // The name and description follow the image until someone types in them.
  const imageInfo = images?.find((i) => i.name === image);
  const [nameTyped, setNameTyped] = useState(environment?.name);
  const [descriptionTyped, setDescriptionTyped] = useState(environment?.description);
  const name = nameTyped ?? template?.label ?? nameFromImage(image);
  const description = descriptionTyped ?? template?.description ?? imageInfo?.description ?? '';
  // As in the agent builder, the slug follows the name until someone types in it.
  const [slugTyped, setSlugTyped] = useState<string | undefined>(environment?.slug);
  const slug = slugTyped ?? deriveSlug(name);

  // What closing would throw away: everything that differs from what the form opened with.
  const entered = JSON.stringify([
    start,
    copyFrom,
    nameTyped,
    slugTyped,
    descriptionTyped,
    image,
    size,
    software,
    egressHosts,
    hostDraft.trim(),
    connectors,
    variables.filter((v) => v.name !== '' || v.value !== ''),
    script,
  ]);
  const [untouched] = useState(() =>
    JSON.stringify([
      'blank',
      '',
      environment?.name,
      environment?.slug,
      environment?.description,
      image,
      sizes ? sizeChoiceFor(environment?.size, sizes) : null,
      software,
      egressHosts,
      '',
      connectors,
      variables,
      script,
    ]),
  );

  // What a template or a copy filled in, back to a blank environment.
  const clear = () => {
    setCopyFrom('');
    setNameTyped(undefined);
    setSlugTyped(undefined);
    setDescriptionTyped(undefined);
    setImage(BASE_IMAGE_NAME);
    setSoftware([]);
    if (sizes) setSize(sizeChoiceFor(undefined, sizes));
    setEgressHosts([]);
    setHostDraft('');
    setConnectors([]);
    setVariables([]);
    setScript('');
  };

  // Copying an environment fills everything it has.
  const copyEnvironment = (id: string) => {
    const env = environments.find((e) => e.id === id);
    if (!env) return;
    setCopyFrom(id);
    setNameTyped(`${env.name} copy`);
    setSlugTyped(undefined);
    setDescriptionTyped(env.description);
    setImage(env.sandboxImage);
    setSoftware(currentVersions(env.software ?? [], catalog));
    if (sizes) setSize(sizeChoiceFor(env.size, sizes));
    setEgressHosts(env.egressHosts);
    setConnectors(env.connectors);
    setVariables(env.variables ?? []);
    setScript(env.setupScript ?? '');
  };

  // A template fills the image, the software and the size.
  const applyTemplate = (next: SoftwareTemplate) => {
    const chosen = next.software.flatMap((s) => {
      const entry = entryOf(catalog, s.name);
      return entry?.enabled ? [{ ...s, version: s.version || entry.default_version }] : [];
    });
    setImage(
      images === null || images.some((i) => i.name === next.sandbox_image)
        ? next.sandbox_image
        : BASE_IMAGE_NAME,
    );
    setSoftware(chosen);
    if (sizes) {
      const preset = templatePreset(next.size, softwareBytes(chosen, catalog), sizes);
      setSize(sizeChoiceFor(sizes.presets.find((p) => p.name === preset)?.size, sizes));
    }
  };

  const chooseStart = (next: StartChoice) => {
    if (next === start) return;
    setStart(next);
    clear();
    const chosen = catalog?.templates.find((t) => templateChoice(t.name) === next);
    if (chosen) applyTemplate(chosen);
  };

  const applySuggestion = (suggestion: RepositorySuggestion) => {
    if (suggestion.sandboxImage) setImage(suggestion.sandboxImage);
    // What was chosen stays; a suggested entry is added, or takes the suggested version.
    if (suggestion.software) {
      const added = currentVersions(suggestion.software, catalog);
      setSoftware((now) => [
        ...now.filter((c) => !added.some((a) => a.name === c.name)),
        ...added.map((a) => ({ ...now.find((c) => c.name === a.name), ...a })),
      ]);
    }
    const preset = sizes?.presets.find((p) => p.name === suggestion.size);
    if (preset && sizes) setSize(sizeChoiceFor(preset.size, sizes));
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
  const badSize = size !== null && sizes !== null && sizeInvalid(size, sizes, bytes);
  const badSoftware = softwareInvalid(software, catalog);
  const namelessVariable = variables.some((v) => !v.name.trim() && v.value !== '');

  const identityHint = nameMissing
    ? 'Enter a name before you continue.'
    : slugError
      ? 'Fix the slug before you continue.'
      : undefined;
  const copyMissing = !isEdit && start === 'copy' && copyFrom === '';
  const imageHint = problem ? 'Choose a valid image.' : undefined;
  const softwareHint = badSoftware ? 'Fix the software before you continue.' : undefined;
  const sizeHint = badSize ? 'Fix the size before you continue.' : undefined;
  const accessHint =
    connectorProblem(connectors) ??
    (hostDraft.trim() ? 'Add the host you typed under Access, or clear its field.' : undefined);
  const setupHint = namelessVariable ? 'Give every variable a name.' : undefined;
  const copyHint = copyMissing ? 'Choose an environment to copy.' : undefined;
  const otherHint = copyHint ?? imageHint ?? softwareHint ?? sizeHint ?? accessHint ?? setupHint;
  const hints: (string | undefined)[] = [
    isEdit ? identityHint : copyHint,
    imageHint,
    softwareHint,
    sizeHint,
    accessHint,
    setupHint,
    identityHint ?? otherHint,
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
    const source = environment ?? environments.find((e) => e.id === copyFrom);
    const payload: EnvironmentRequest = {
      slug,
      name: name.trim(),
      description: description.trim(),
      sandbox_image: image,
      // Without the size limits the wizard keeps the saved or copied size, or the platform default.
      size:
        size && sizes
          ? sizeRequest(size, sizes)
          : (source?.size ?? { cpu: '', memory: '', disk: '' }),
      egress_hosts: egressHosts,
      connectors,
      // A save replaces these too: left out, they are cleared.
      software,
      variables: variables
        .map((v) => ({ name: v.name.trim(), value: v.value }))
        .filter((v) => v.name !== ''),
      setup_script: script.trim() ? script : '',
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
    software,
    variables,
    script,
    isEdit,
    environment,
    environments,
    copyFrom,
    onSaved,
  ]);

  const refused = submitError ? refusedVariable(submitError.message) : null;
  const atRow = step === SETUP && variables.some((v) => v.name.trim() === refused);
  const errorAlert =
    submitError && submitError.step === step && !atRow ? (
      <Alert variant="error">{plain(submitError.message)}</Alert>
    ) : null;

  const savedGuide =
    isEdit && sameSelection(software, environment.software ?? []) && environment.agentGuide;
  const guide = savedGuide
    ? { text: savedGuide, saved: true }
    : { text: guidePreview(software, catalog), saved: false };
  // The versions a saved environment names and the catalogue no longer has.
  const retired = Object.fromEntries(
    (environment?.outdatedSoftware ?? []).map((o) => [o.name, o.version]),
  );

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

  // What the draft can reach, with the hosts its connections open once the preview answers.
  const reachable = access && !accessError ? access.hosts : egressHosts;
  const anyHost = opensAnyHost(egressHosts);
  // One that is gone opens nothing. Without the list, which those are is not known.
  const usable = connections
    ? connectors.filter((c) => connections.some((conn) => conn.name === c.connection))
    : connectors;

  const body = (() => {
    switch (step) {
      case START:
        return isEdit ? (
          <SectionHeading title="Identity">
            {errorAlert}
            {identityFields}
          </SectionHeading>
        ) : (
          <SectionHeading
            title="Start"
            description="A template fills in the image, software and size."
          >
            {errorAlert}
            <StartStep
              choice={start}
              onChoose={chooseStart}
              environments={environments}
              copyFrom={copyFrom}
              onCopy={copyEnvironment}
              catalog={catalog}
              onSkip={
                template || (start === 'copy' && !copyMissing) ? () => goTo(REVIEW) : undefined
              }
            />
            <SuggestFromRepository onApply={applySuggestion} />
          </SectionHeading>
        );
      case IMAGE:
        return (
          <SectionHeading title="Image" description={SANDBOX_INTRO}>
            {errorAlert}
            <ImageChoice images={images} value={image} onChange={setImage} />
          </SectionHeading>
        );
      case SOFTWARE:
        return (
          <SectionHeading
            title="Software"
            description="Every sandbox of this environment starts with what you tick."
          >
            {errorAlert}
            <SuggestFromRepository onApply={applySuggestion} />
            {catalog ? (
              <SoftwareStep
                catalog={catalog}
                value={software}
                onChange={setSoftware}
                retired={retired}
                mayChangeSettings={mayChangeSettings}
                guide={guide}
              />
            ) : (
              <Stack gap="snug">
                <Text size="caption" color="muted">
                  Could not load the software catalogue. What is already chosen is kept.
                </Text>
                <SoftwareChips software={software} />
              </Stack>
            )}
          </SectionHeading>
        );
      case SIZE:
        return (
          <SectionHeading title="Size" description="What each run of this environment may use.">
            {errorAlert}
            {size && sizes ? (
              <SizeStep
                report={sizes}
                value={size}
                onChange={setSize}
                software={software}
                onSoftwareChange={setSoftware}
                catalog={catalog}
                softwareBytes={bytes}
                usage={environment?.usage}
              />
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
                {reachSentence(egressHosts.length, usable.length)}
              </Text>
            )}
            <Stack gap="snug">
              <SectionLabel>Hosts</SectionLabel>
              <EgressHostsEditor
                value={egressHosts}
                onChange={setEgressHosts}
                draft={hostDraft}
                onDraftChange={setHostDraft}
              />
            </Stack>
            <Stack gap="snug">
              <SectionLabel>Connections</SectionLabel>
              {connections ? (
                <ConnectionCards
                  available={connections}
                  value={connectors}
                  onChange={setConnectors}
                />
              ) : (
                <Text size="caption" color="muted">
                  Could not load the connections. What is already chosen is kept.
                </Text>
              )}
            </Stack>
          </SectionHeading>
        );
      case SETUP:
        return (
          <SectionHeading title="Setup" description="Both are optional.">
            {errorAlert}
            <SetupStep
              script={script}
              onScriptChange={setScript}
              variables={variables}
              onVariablesChange={(next) => {
                setVariables(next);
                setSubmitError(null);
              }}
              refusal={
                atRow && submitError && refused
                  ? { name: refused, message: plain(submitError.message) }
                  : null
              }
            />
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
                  label: 'Software',
                  value: software.length
                    ? software.map((v) => softwareName(v, catalog)).join(', ')
                    : 'None',
                },
                {
                  label: 'Size',
                  value:
                    size && sizes
                      ? sizeLabel(sizeRequest(size, sizes)) || 'Platform default'
                      : 'Platform default',
                },
                { label: 'Setup script', value: script.trim() ? 'Runs before the agent' : 'None' },
                {
                  label: 'Variables',
                  value:
                    variables
                      .map((v) => v.name.trim())
                      .filter(Boolean)
                      .join(', ') || 'None',
                },
              ]}
            />
            {guide.text && (
              <Stack gap="tight">
                <SectionLabel>What the agent is told</SectionLabel>
                <AgentGuide text={guide.text} />
                {!guide.saved && (
                  <Text size="micro" color="subtle">
                    A preview. The values of variables show after you save.
                  </Text>
                )}
              </Stack>
            )}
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
      dirty={!submitting && entered !== untouched}
      icon="layers"
      title={isEdit ? 'Edit environment' : 'New environment'}
      subtitle={environment?.name}
      hint={hint}
      steps={
        <Wizard.Steps
          label={isEdit ? 'Edit environment' : 'Create environment'}
          steps={isEdit ? EDIT_STEPS : STEPS}
          current={step}
          maxVisited={maxVisited}
          onGoTo={goTo}
        />
      }
      footer={
        <Wizard.Footer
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
          <Stack
            gap="relaxed"
            style={{ width: '100%', maxWidth: WIDTH[step] ?? '40rem', margin: '0 auto' }}
          >
            {body}
          </Stack>
        </TooltipProvider>
      </Stack>
    </Wizard>
  );
}

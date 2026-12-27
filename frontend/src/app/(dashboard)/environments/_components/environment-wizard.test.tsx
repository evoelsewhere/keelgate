import { beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { TooltipProvider } from '@keelgate/hades';
import type * as Hades from '@keelgate/hades';
import type {
  ConnectionCatalogEntry,
  EnvironmentSizeReport,
  SandboxImage,
} from '@keelgate/shared/api';
import { EnvironmentWizard, nameFromImage, stepForError } from './environment-wizard';
import type { EnvironmentRow } from '../_types';
import { MOCK_SIZE_REPORT, MOCK_SOFTWARE } from './software-mock-data';
import type { RepositorySuggestion } from './suggest/suggest-from-repository';

const createEnvironment = vi.fn();
const updateEnvironment = vi.fn();

vi.mock('../_services/environments-api', () => ({
  createEnvironment: (...args: unknown[]) => createEnvironment(...args),
  updateEnvironment: (...args: unknown[]) => updateEnvironment(...args),
  previewEnvironmentAccess: () => new Promise(() => {}),
}));

vi.mock('@keelgate/components', async () => ({
  ...(await vi.importActual<object>('@keelgate/components/option-row')),
  ...(await vi.importActual<object>('@keelgate/components/software-chips')),
  ConnectionCards: () => null,
}));

// The dialog of the suggestions has its own tests; here each press applies the next one.
const suggestions: RepositorySuggestion[] = [];
vi.mock('./suggest/suggest-from-repository', async () => {
  const { Button } = await vi.importActual<typeof Hades>('@keelgate/hades');
  return {
    SuggestFromRepository: ({ onApply }: { onApply: (s: RepositorySuggestion) => void }) => (
      <Button type="button" onClick={() => onApply(suggestions.shift() ?? {})}>
        Apply a suggestion
      </Button>
    ),
  };
});

const IMAGES: SandboxImage[] = [
  { name: 'acme-go', description: 'Go and buf.', image: 'r/go:1', valid: true, warm: true },
  {
    name: 'acme-ops',
    description: '',
    image: 'r/ops:1',
    valid: false,
    problem: 'runs as root',
    warm: false,
  },
  {
    name: 'keelgate-base',
    description: 'Go and Python.',
    image: 'r/base:1',
    valid: true,
    warm: true,
  },
];

const ROW: EnvironmentRow = {
  id: 'env-1',
  slug: 'ops',
  name: 'Ops',
  description: '',
  sandboxImage: 'acme-ops',
  size: { cpu: '1', memory: '2Gi', disk: '5Gi' },
  egressHosts: [],
  connectors: [],
  createdAt: '',
  updatedAt: '',
  declared: false,
};

const REVIEW_ROW: EnvironmentRow = {
  id: 'env-2',
  slug: 'code-review',
  name: 'Code review',
  description: 'Reviews pull requests.',
  sandboxImage: 'acme-go',
  size: { cpu: '8', memory: '16Gi', disk: '50Gi' },
  egressHosts: ['api.github.com'],
  connectors: [{ connection: 'github', actions: ['contents:read'] }],
  createdAt: '',
  updatedAt: '',
  declared: false,
};

const preset = (
  name: 'small' | 'medium' | 'large' | 'x-large',
  size: [string, string, string],
) => ({
  name,
  label: { small: 'Small', medium: 'Medium', large: 'Large', 'x-large': 'X-Large' }[name],
  size: { cpu: size[0], memory: size[1], disk: size[2] },
  fits: true,
  reason: '',
  at_once: 1,
});

/** A largest size of 8 CPU, 16 GB and 50 GB, on a server with room for it. */
const SIZES: EnvironmentSizeReport = {
  ...MOCK_SIZE_REPORT,
  max: { cpu: '8', memory: '16Gi', disk: '50Gi' },
  presets: [
    preset('small', ['1', '2Gi', '5Gi']),
    preset('medium', ['2', '4Gi', '10Gi']),
    preset('large', ['4', '8Gi', '20Gi']),
    preset('x-large', ['8', '16Gi', '50Gi']),
  ],
};

function renderWizard(
  environment: EnvironmentRow | null,
  {
    images = IMAGES,
    sizes = SIZES,
    environments = [REVIEW_ROW],
    catalog = MOCK_SOFTWARE,
    connections = [],
    mayChangeSettings = false,
  }: {
    images?: SandboxImage[] | null;
    sizes?: EnvironmentSizeReport | null;
    environments?: EnvironmentRow[];
    catalog?: typeof MOCK_SOFTWARE | null;
    connections?: ConnectionCatalogEntry[] | null;
    mayChangeSettings?: boolean;
  } = {},
) {
  const onSaved = vi.fn();
  const { unmount } = render(
    <TooltipProvider>
      <EnvironmentWizard
        environment={environment}
        environments={environments}
        connections={connections}
        images={images}
        sizes={sizes}
        catalog={catalog}
        mayChangeSettings={mayChangeSettings}
        onClose={vi.fn()}
        onSaved={onSaved}
      />
    </TooltipProvider>,
  );
  return { dialog: within(screen.getByRole('dialog')), onSaved, unmount };
}

type Dialog = ReturnType<typeof within>;

// A required field's label ends with an asterisk.
const field = (dialog: Dialog, label: string) => dialog.getByLabelText(new RegExp(`^${label}`));

const value = (dialog: Dialog, label: string) => (field(dialog, label) as HTMLInputElement).value;

const type = (dialog: Dialog, label: string, text: string) =>
  fireEvent.change(field(dialog, label), { target: { value: text } });

const continueButton = (dialog: Dialog) => dialog.getByRole('button', { name: 'Continue' });

const next = (dialog: Dialog) => fireEvent.click(continueButton(dialog));

// The desktop rail's step buttons carry the step title; the mobile rail's carry only the number.
const goToStep = (dialog: Dialog, title: string) =>
  fireEvent.click(dialog.getByRole('button', { name: new RegExp(title) }));

const choose = (dialog: Dialog, radio: string) =>
  fireEvent.click(dialog.getByRole('radio', { name: radio }));

/** A template can have the name of an environment, so the one to copy is found in its own group. */
const chooseCopy = (dialog: Dialog, name: string) =>
  fireEvent.click(
    within(dialog.getByRole('radiogroup', { name: 'Environment to copy' })).getByRole('radio', {
      name,
    }),
  );

/** Presses Continue a number of times. */
const onward = (dialog: Dialog, times: number) => {
  for (let i = 0; i < times; i++) next(dialog);
};

const TO_IMAGE = 1;
const TO_SOFTWARE = 2;
const TO_SIZE = 3;
const TO_ACCESS = 4;
const TO_SETUP = 5;

/** A new environment is named on the review, the last step. */
const goToReview = (dialog: Dialog) => onward(dialog, 6);

const names = (dialog: Dialog) => [
  value(dialog, 'Name'),
  value(dialog, 'Slug'),
  value(dialog, 'Description'),
];

/** Moves from Start to Review and creates the environment. */
async function createFromStart(dialog: Dialog, onSaved: () => void) {
  goToReview(dialog);
  fireEvent.click(dialog.getByRole('button', { name: 'Create environment' }));
  await waitFor(() => expect(onSaved).toHaveBeenCalled());
}

describe('EnvironmentWizard create', () => {
  beforeEach(() => {
    createEnvironment.mockReset().mockResolvedValue({ environment: null, error: null });
    updateEnvironment.mockReset().mockResolvedValue({ environment: null, error: null });
  });

  it('starts new or from a copy, and names the environment after its image on the review', () => {
    const { dialog } = renderWizard(null);
    expect(dialog.getByRole('radio', { name: 'Start blank' })).toBeChecked();
    expect(dialog.queryByLabelText(/^Name/)).toBeNull();
    onward(dialog, TO_IMAGE);
    choose(dialog, 'acme-go');
    onward(dialog, 5);
    expect(names(dialog)).toEqual(['Go', 'go', 'Go and buf.']);
  });

  it('derives the slug from the name until the slug is edited', () => {
    const { dialog } = renderWizard(null);
    goToReview(dialog);
    type(dialog, 'Name', 'Payments / Review');
    expect(value(dialog, 'Slug')).toBe('payments-review');
    type(dialog, 'Slug', 'Payments Bot');
    expect(value(dialog, 'Slug')).toBe('payments-bot');
    type(dialog, 'Name', 'Something else');
    expect(value(dialog, 'Slug')).toBe('payments-bot');
  });

  it('needs a name and a valid slug before creating', () => {
    const { dialog } = renderWizard(null);
    goToReview(dialog);
    const create = () => dialog.getByRole('button', { name: 'Create environment' });
    type(dialog, 'Name', '  ');
    expect(dialog.getByText('Enter a name.')).toBeInTheDocument();
    expect(dialog.getByText('Enter a name before you continue.')).toBeInTheDocument();
    expect(create()).toBeDisabled();

    type(dialog, 'Name', 'Go');
    type(dialog, 'Slug', '-');
    expect(dialog.getByText('Use lowercase letters, digits and hyphens.')).toBeInTheDocument();
    expect(dialog.getByText('Fix the slug before you continue.')).toBeInTheDocument();
    expect(create()).toBeDisabled();
  });

  it('says in words why an image cannot be chosen', () => {
    const { dialog } = renderWizard(null);
    onward(dialog, TO_IMAGE);
    expect(dialog.getByRole('radio', { name: 'acme-ops' })).toBeDisabled();
    expect(dialog.getByText('Runs as root')).toBeInTheDocument();
  });

  it('shows the images a few at a time, keeps the chosen one in view and searches them', () => {
    const many = Array.from({ length: 12 }, (_, i) => ({
      name: `img-${i}`,
      description: i === 11 ? 'Has buf.' : 'Plain.',
      image: `r/${i}`,
      valid: true,
      warm: false,
    }));
    const { dialog } = renderWizard({ ...REVIEW_ROW, sandboxImage: 'img-9' }, { images: many });
    goToStep(dialog, 'Image');
    expect(dialog.getByRole('radio', { name: 'img-9' })).toBeChecked();
    expect(dialog.queryByRole('radio', { name: 'img-7' })).toBeNull();
    expect(dialog.getByText('5 of 12')).toBeInTheDocument();
    fireEvent.click(dialog.getByRole('button', { name: 'Show more' }));
    expect(dialog.getByRole('radio', { name: 'img-7' })).toBeInTheDocument();
    fireEvent.change(dialog.getByRole('searchbox', { name: 'Search images' }), {
      target: { value: 'buf' },
    });
    expect(dialog.getByRole('radio', { name: 'img-11' })).toBeInTheDocument();
    expect(dialog.getByRole('radio', { name: 'img-9' })).toBeChecked();
    expect(dialog.queryByRole('radio', { name: 'img-0' })).toBeNull();
  });

  it('says on the access step how much agents can reach, and warns of any host', () => {
    const { dialog } = renderWizard(null);
    onward(dialog, TO_ACCESS);
    expect(
      dialog.getByText('Agents cannot reach anything outside the sandbox.'),
    ).toBeInTheDocument();
    type(dialog, 'Add a host', 'api.github.com');
    fireEvent.click(dialog.getByRole('button', { name: 'Add' }));
    expect(dialog.getByText('Agents can reach 1 host.')).toBeInTheDocument();
    type(dialog, 'Add a host', '*');
    fireEvent.click(dialog.getByRole('button', { name: 'Add' }));
    expect(
      dialog.getByText('Any host is allowed. Agents can send data anywhere on the internet.'),
    ).toBeInTheDocument();
    fireEvent.click(dialog.getByRole('button', { name: 'Remove *' }));
    expect(dialog.getByText('Agents can reach 1 host.')).toBeInTheDocument();
  });

  it('does not go on without a host that was typed and not added', async () => {
    const { dialog, onSaved } = renderWizard(null);
    onward(dialog, TO_ACCESS);
    type(dialog, 'Add a host', 'api.github.com');
    expect(continueButton(dialog)).toBeDisabled();
    expect(
      dialog.getByText('Add the host you typed under Access, or clear its field.'),
    ).toBeInTheDocument();
    // Another step does not lose it.
    goToStep(dialog, 'Size');
    goToStep(dialog, 'Access');
    expect(value(dialog, 'Add a host')).toBe('api.github.com');
    fireEvent.click(dialog.getByRole('button', { name: 'Add' }));
    onward(dialog, 2);
    fireEvent.click(dialog.getByRole('button', { name: 'Create environment' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(createEnvironment).toHaveBeenCalledWith(
      expect.objectContaining({ egress_hosts: ['api.github.com'] }),
    );
  });

  it('goes on once the field is cleared', () => {
    const { dialog } = renderWizard(null);
    onward(dialog, TO_ACCESS);
    type(dialog, 'Add a host', 'api.github.com');
    type(dialog, 'Add a host', ' ');
    expect(continueButton(dialog)).toBeEnabled();
  });

  it('leaves a connection that is gone out of what agents can reach, but only when it knows', () => {
    const github = {
      name: 'github',
      adapter: 'github_app',
      actions: ['issues:read'],
      baseline: [],
    };
    const environment = {
      ...REVIEW_ROW,
      egressHosts: [],
      connectors: [
        { connection: 'github', actions: ['issues:read'] },
        { connection: 'jira', actions: ['read'] },
      ],
    };
    const { dialog, unmount } = renderWizard(environment, { connections: [github] });
    onward(dialog, TO_ACCESS);
    expect(dialog.getByText('Agents can reach 1 connection.')).toBeInTheDocument();
    unmount();

    const failed = renderWizard(environment, { connections: null }).dialog;
    onward(failed, TO_ACCESS);
    expect(failed.getByText('Agents can reach 2 connections.')).toBeInTheDocument();
  });

  it('names the two lists of the review for what they hold', () => {
    const { dialog } = renderWizard(null);
    choose(dialog, 'Copy an environment');
    chooseCopy(dialog, 'Code review');
    goToReview(dialog);
    expect(dialog.getByText('Hosts agents can reach')).toBeInTheDocument();
    expect(dialog.getByText('Connections agents can use')).toBeInTheDocument();
    expect(dialog.queryByText('Agents can reach')).toBeNull();
  });

  it('says on the review that agents cannot reach anything when nothing is chosen', () => {
    const { dialog } = renderWizard(null);
    goToReview(dialog);
    expect(
      dialog.getByText('Agents cannot reach anything outside the sandbox.'),
    ).toBeInTheDocument();
  });

  it('sends the slug, name, image and the default size', async () => {
    const { dialog, onSaved } = renderWizard(null);
    onward(dialog, TO_IMAGE);
    choose(dialog, 'acme-go');
    onward(dialog, 5);
    type(dialog, 'Name', 'Go services');
    fireEvent.click(dialog.getByRole('button', { name: 'Create environment' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(createEnvironment).toHaveBeenCalledWith({
      slug: 'go-services',
      name: 'Go services',
      description: 'Go and buf.',
      sandbox_image: 'acme-go',
      size: { cpu: '2', memory: '4Gi', disk: '10Gi' },
      egress_hosts: [],
      connectors: [],
      software: [],
      variables: [],
      setup_script: '',
    });
  });

  it('copies an environment with everything it has', async () => {
    const { dialog, onSaved } = renderWizard(null);
    choose(dialog, 'Copy an environment');
    chooseCopy(dialog, 'Code review');
    onward(dialog, TO_SIZE);
    expect(dialog.getByRole('radio', { name: 'X-Large' })).toBeChecked();
    onward(dialog, 3);
    expect(names(dialog)).toEqual([
      'Code review copy',
      'code-review-copy',
      'Reviews pull requests.',
    ]);
    fireEvent.click(dialog.getByRole('button', { name: 'Create environment' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(createEnvironment).toHaveBeenCalledWith(
      expect.objectContaining({
        slug: 'code-review-copy',
        sandbox_image: 'acme-go',
        size: { cpu: '8', memory: '16Gi', disk: '50Gi' },
        egress_hosts: ['api.github.com'],
        connectors: [{ connection: 'github', actions: ['contents:read'] }],
      }),
    );
  });

  it('drops what a copy filled in when going back to an image', async () => {
    const { dialog, onSaved } = renderWizard(null);
    choose(dialog, 'Copy an environment');
    chooseCopy(dialog, 'Code review');
    choose(dialog, 'Start blank');
    await createFromStart(dialog, onSaved);
    expect(createEnvironment).toHaveBeenCalledWith(
      expect.objectContaining({
        sandbox_image: 'keelgate-base',
        size: SIZES.default,
        egress_hosts: [],
        connectors: [],
      }),
    );
  });

  it('lets a hyphen be typed into the slug', () => {
    const { dialog } = renderWizard(null);
    goToReview(dialog);
    type(dialog, 'Slug', 'go-');
    expect(value(dialog, 'Slug')).toBe('go-');
    expect(dialog.getByText('Use lowercase letters, digits and hyphens.')).toBeInTheDocument();
    type(dialog, 'Slug', 'go-s');
    expect(value(dialog, 'Slug')).toBe('go-s');
  });

  it('needs an environment chosen before continuing from a copy', () => {
    const { dialog } = renderWizard(null);
    choose(dialog, 'Copy an environment');
    expect(dialog.getByText('Choose an environment to copy.')).toBeInTheDocument();
    expect(continueButton(dialog)).toBeDisabled();
    chooseCopy(dialog, 'Code review');
    expect(continueButton(dialog)).toBeEnabled();
  });

  it('blocks creating from the Review step with an invalid Custom size', () => {
    const { dialog } = renderWizard(null);
    goToReview(dialog);
    goToStep(dialog, 'Size');
    choose(dialog, 'Custom');
    type(dialog, 'CPU', '12');
    goToStep(dialog, 'Review');
    expect(dialog.getByText('Fix the size before you continue.')).toBeInTheDocument();
    expect(dialog.getByRole('button', { name: 'Create environment' })).toBeDisabled();
  });

  it('says so when there is no environment to copy', () => {
    const { dialog } = renderWizard(null, { environments: [] });
    choose(dialog, 'Copy an environment');
    expect(dialog.getByText('There are no environments to copy yet.')).toBeInTheDocument();
  });

  it('checks Custom sizes against the maximum and sends them in Gi', async () => {
    const { dialog, onSaved } = renderWizard(null);
    onward(dialog, TO_SIZE);
    expect(dialog.getByRole('radio', { name: 'Medium' })).toBeChecked();
    choose(dialog, 'Custom');
    type(dialog, 'CPU', '12');
    expect(dialog.getByText('CPU can be at most 8 cores.')).toBeInTheDocument();
    expect(dialog.getByText('Fix the size before you continue.')).toBeInTheDocument();
    expect(continueButton(dialog)).toBeDisabled();
    type(dialog, 'CPU', '4');
    type(dialog, 'Memory', '6');
    onward(dialog, 3);
    expect(dialog.getByText('4 CPU, 6 GB, 10 GB disk')).toBeInTheDocument();
    fireEvent.click(dialog.getByRole('button', { name: 'Create environment' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(createEnvironment).toHaveBeenCalledWith(
      expect.objectContaining({ size: { cpu: '4', memory: '6Gi', disk: '10Gi' } }),
    );
  });

  it('sends the quantities of the preset the API answers', async () => {
    const { dialog, onSaved } = renderWizard(null);
    onward(dialog, TO_SIZE);
    choose(dialog, 'Small');
    onward(dialog, 3);
    fireEvent.click(dialog.getByRole('button', { name: 'Create environment' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(createEnvironment).toHaveBeenLastCalledWith(
      expect.objectContaining({ size: { cpu: '1', memory: '2Gi', disk: '5Gi' } }),
    );

    goToStep(dialog, 'Size');
    choose(dialog, 'X-Large');
    goToStep(dialog, 'Review');
    fireEvent.click(dialog.getByRole('button', { name: 'Create environment' }));
    await waitFor(() => expect(createEnvironment).toHaveBeenCalledTimes(2));
    expect(createEnvironment).toHaveBeenLastCalledWith(
      expect.objectContaining({ size: SIZES.max }),
    );
  });

  it('stays on the review with the API error when the slug is taken', async () => {
    createEnvironment.mockResolvedValue({
      environment: null,
      error: 'environment slug already taken for this tenant',
    });
    const { dialog } = renderWizard(null);
    goToReview(dialog);
    fireEvent.click(dialog.getByRole('button', { name: 'Create environment' }));
    expect(
      await dialog.findByText('Environment slug already taken for this tenant'),
    ).toBeInTheDocument();
    expect(field(dialog, 'Slug')).toBeInTheDocument();
  });

  it('shows a note in place of the images when only the base image exists', () => {
    const { dialog } = renderWizard(null, {
      images: IMAGES.filter((i) => i.name === 'keelgate-base'),
    });
    onward(dialog, TO_IMAGE);
    expect(
      dialog.getByText(/Only the base image is available. Platform teams can register more./),
    ).toBeInTheDocument();
    expect(dialog.queryByRole('radio', { name: 'keelgate-base' })).not.toBeInTheDocument();
  });

  it('keeps a copied size when the size limits did not load', async () => {
    const { dialog, onSaved } = renderWizard(null, { sizes: null });
    choose(dialog, 'Copy an environment');
    chooseCopy(dialog, 'Code review');
    await createFromStart(dialog, onSaved);
    expect(createEnvironment).toHaveBeenCalledWith(
      expect.objectContaining({ size: REVIEW_ROW.size }),
    );
  });

  it('carries on without the image list or the size limits', async () => {
    const { dialog, onSaved } = renderWizard(null, { images: null, sizes: null });
    onward(dialog, TO_IMAGE);
    expect(dialog.getByText('Could not load the registered images.')).toBeInTheDocument();
    onward(dialog, 2);
    expect(
      dialog.getByText('Could not load the size limits. They are checked when you save.'),
    ).toBeInTheDocument();
    onward(dialog, 3);
    fireEvent.click(dialog.getByRole('button', { name: 'Create environment' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(createEnvironment).toHaveBeenCalledWith(
      expect.objectContaining({
        sandbox_image: 'keelgate-base',
        size: { cpu: '', memory: '', disk: '' },
      }),
    );
  });
});

describe('EnvironmentWizard software, size and setup', () => {
  beforeEach(() => {
    createEnvironment.mockReset().mockResolvedValue({ environment: null, error: null });
    updateEnvironment.mockReset().mockResolvedValue({ environment: null, error: null });
  });

  const EVERYTHING: EnvironmentRow = {
    ...REVIEW_ROW,
    size: { cpu: '4', memory: '8Gi', disk: '20Gi' },
    software: [
      { name: 'postgresql', version: '17', memory: '1Gi' },
      { name: 'custom/search', version: '2' },
    ],
    variables: [{ name: 'LOG_LEVEL', value: 'debug' }],
    setupScript: 'npm ci\n',
  };

  it('creates from a template, which fills the image, software and size', async () => {
    const { dialog, onSaved } = renderWizard(null, {
      images: [...IMAGES, { ...IMAGES[0]!, name: 'keelgate-go' }],
    });
    choose(dialog, 'Go service');
    fireEvent.click(dialog.getByRole('button', { name: 'Go straight to Review' }));
    fireEvent.click(dialog.getByRole('button', { name: 'Create environment' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(createEnvironment).toHaveBeenCalledWith(
      expect.objectContaining({
        name: 'Go service',
        sandbox_image: 'keelgate-go',
        size: { cpu: '2', memory: '4Gi', disk: '10Gi' },
        software: [
          { name: 'postgresql', version: '18' },
          { name: 'redis', version: '8' },
        ],
      }),
    );
  });

  it('saves software, variables and the script that were set elsewhere', async () => {
    const { dialog, onSaved } = renderWizard(EVERYTHING);
    type(dialog, 'Name', 'Renamed');
    goToStep(dialog, 'Review');
    fireEvent.click(dialog.getByRole('button', { name: 'Save changes' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(updateEnvironment).toHaveBeenCalledWith(
      'env-2',
      expect.objectContaining({
        size: EVERYTHING.size,
        software: EVERYTHING.software,
        variables: EVERYTHING.variables,
        setup_script: EVERYTHING.setupScript,
      }),
    );
  });

  it('says what runs used at the Size step and applies the suggested size', async () => {
    const usage = {
      runs: 9,
      days: 30,
      peak_memory_bytes: 2 ** 30,
      cpu_seconds: 1,
      out_of_memory_runs: 0,
      services: [],
      suggestion: { size: 'small' as const, memory: '2Gi', reason: 'Small leaves room.' },
    };
    const { dialog, onSaved } = renderWizard({ ...EVERYTHING, software: [], usage });
    goToStep(dialog, 'Size');
    expect(
      dialog.getByText('9 runs of the last 30 days used at most 1 GB of 8 GB of memory.'),
    ).toBeInTheDocument();
    fireEvent.click(dialog.getByRole('button', { name: 'Apply Small' }));
    expect(dialog.getByRole('radio', { name: 'Small' })).toBeChecked();
    expect(dialog.queryByRole('button', { name: 'Apply Small' })).toBeNull();
    goToStep(dialog, 'Review');
    fireEvent.click(dialog.getByRole('button', { name: 'Save changes' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(updateEnvironment).toHaveBeenCalledWith(
      'env-2',
      expect.objectContaining({ size: { cpu: '1', memory: '2Gi', disk: '5Gi' } }),
    );
  });

  it('asks before closing only when something was entered', () => {
    for (const environment of [null, EVERYTHING]) {
      const { dialog } = renderWizard(environment);
      fireEvent.click(dialog.getByRole('button', { name: /^Close/ }));
      expect(screen.queryByRole('dialog', { name: 'Discard your changes?' })).toBeNull();
      cleanup();
    }
    const { dialog } = renderWizard(EVERYTHING);
    type(dialog, 'Name', 'Renamed');
    fireEvent.click(dialog.getByRole('button', { name: /^Close/ }));
    expect(screen.getByRole('dialog', { name: 'Discard your changes?' })).toBeInTheDocument();
    cleanup();
    const { dialog: typed } = renderWizard(EVERYTHING);
    goToStep(typed, 'Access');
    type(typed, 'Add a host', 'api.github.com');
    fireEvent.click(typed.getByRole('button', { name: /^Close/ }));
    expect(screen.getByRole('dialog', { name: 'Discard your changes?' })).toBeInTheDocument();
  });

  it('keeps them when the catalogue did not load', async () => {
    const { dialog, onSaved } = renderWizard(EVERYTHING, { catalog: null, sizes: null });
    goToStep(dialog, 'Software');
    expect(dialog.getByText(/Could not load the software catalogue/)).toBeInTheDocument();
    goToStep(dialog, 'Review');
    fireEvent.click(dialog.getByRole('button', { name: 'Save changes' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(updateEnvironment).toHaveBeenCalledWith(
      'env-2',
      expect.objectContaining({ software: EVERYTHING.software, size: EVERYTHING.size }),
    );
  });

  it('says why a preset does not fit with the software, and offers it no more', () => {
    const { dialog } = renderWizard(null, {
      sizes: { ...SIZES, max: { cpu: '8', memory: '4Gi', disk: '50Gi' } },
    });
    onward(dialog, TO_SOFTWARE);
    fireEvent.click(dialog.getByRole('checkbox', { name: 'PostgreSQL' }));
    goToStep(dialog, 'Software');
    onward(dialog, 1);
    expect(dialog.getByRole('radio', { name: 'Large' })).toBeDisabled();
    expect(
      dialog.getAllByText(/of memory with its software, and the largest size is 4 GB/).length,
    ).toBeGreaterThan(0);
    expect(continueButton(dialog)).toBeDisabled();
    choose(dialog, 'Small');
    expect(continueButton(dialog)).toBeEnabled();
  });

  it('checks a custom size with the memory of the software', () => {
    const { dialog } = renderWizard(null);
    onward(dialog, TO_SOFTWARE);
    fireEvent.click(dialog.getByRole('checkbox', { name: 'PostgreSQL' }));
    onward(dialog, 1);
    choose(dialog, 'Custom');
    type(dialog, 'Memory', '16');
    expect(
      dialog.getByText('With its software this needs 16.5 GB, and at most 16 GB fit.'),
    ).toBeInTheDocument();
    expect(continueButton(dialog)).toBeDisabled();
  });

  it('does not let a turned-off entry be chosen, and links an administrator to the setting', () => {
    const { dialog } = renderWizard(null, { mayChangeSettings: true });
    onward(dialog, TO_SOFTWARE);
    expect(dialog.getByRole('checkbox', { name: 'MongoDB' })).toBeDisabled();
    expect(dialog.getByText(/Turned off by an administrator/)).toBeInTheDocument();
    expect(dialog.getAllByRole('link', { name: 'Platform settings' }).length).toBeGreaterThan(0);
  });

  it('blocks saving a chosen entry that is turned off until it is removed', () => {
    const { dialog } = renderWizard({ ...REVIEW_ROW, software: [{ name: 'mongodb' }] });
    goToStep(dialog, 'Software');
    expect(dialog.getByText('MongoDB is turned off.')).toBeInTheDocument();
    expect(continueButton(dialog)).toBeDisabled();
    fireEvent.click(dialog.getByRole('button', { name: 'Remove MongoDB' }));
    expect(continueButton(dialog)).toBeEnabled();
  });

  it('says that terms have to be accepted first, with a link to them', () => {
    const { dialog } = renderWizard(null);
    onward(dialog, TO_SOFTWARE);
    expect(dialog.getByRole('checkbox', { name: 'SQL Server' })).toBeDisabled();
    expect(dialog.getByRole('link', { name: 'Read the terms' })).toHaveAttribute(
      'href',
      'https://www.microsoft.com/licensing/terms',
    );
  });

  it('opens a group when asked and finds folded entries by search', () => {
    const { dialog } = renderWizard(null);
    onward(dialog, TO_SOFTWARE);
    expect(dialog.queryByRole('checkbox', { name: 'Node.js' })).toBeNull();
    fireEvent.click(dialog.getByRole('button', { name: /^Languages/ }));
    expect(dialog.getByRole('checkbox', { name: 'Node.js' })).toBeInTheDocument();
    fireEvent.change(dialog.getByRole('searchbox', { name: 'Search software' }), {
      target: { value: 'rabbit' },
    });
    expect(dialog.getByRole('checkbox', { name: 'RabbitMQ' })).toBeInTheDocument();
  });

  it('shows the API refusal of a variable at its row', async () => {
    createEnvironment.mockResolvedValue({
      environment: null,
      error: 'invalid environment: variable TOKEN looks like a key. A variable is not a secret',
    });
    const { dialog } = renderWizard(null);
    onward(dialog, TO_SETUP);
    fireEvent.click(dialog.getByRole('button', { name: 'Add variable' }));
    type(dialog, 'Variable 1 name', 'TOKEN');
    type(dialog, 'Variable 1 value', 'x');
    onward(dialog, 1);
    fireEvent.click(dialog.getByRole('button', { name: 'Create environment' }));
    expect(await dialog.findByText(/Variable TOKEN looks like a key/)).toBeInTheDocument();
    expect(field(dialog, 'Variable 1 name')).toHaveAttribute(
      'aria-describedby',
      'variable-0-error',
    );
  });
});

describe('EnvironmentWizard edit', () => {
  beforeEach(() => {
    updateEnvironment.mockReset().mockResolvedValue({ environment: null, error: null });
  });

  it('opens on the name with the slug locked', () => {
    const { dialog } = renderWizard(REVIEW_ROW);
    expect(screen.getByRole('dialog', { name: 'Edit environment' })).toBeInTheDocument();
    expect(dialog.getAllByText('Code review').length).toBeGreaterThan(0);
    expect(dialog.queryByText('Start blank')).not.toBeInTheDocument();
    expect(value(dialog, 'Name')).toBe('Code review');
    expect(value(dialog, 'Slug')).toBe('code-review');
    expect(field(dialog, 'Slug')).toHaveAttribute('readonly');
    expect(
      dialog.getByText('Agents select the environment by its slug. It cannot change.'),
    ).toBeInTheDocument();
  });

  it('saves a new name under the same slug and keeps the saved size', async () => {
    const { dialog, onSaved } = renderWizard(REVIEW_ROW);
    type(dialog, 'Name', 'Payments review');
    expect(value(dialog, 'Slug')).toBe('code-review');
    goToStep(dialog, 'Review');
    expect(
      dialog.getByText('Check the details below, then save your changes.'),
    ).toBeInTheDocument();
    fireEvent.click(dialog.getByRole('button', { name: 'Save changes' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(updateEnvironment).toHaveBeenCalledWith(
      'env-2',
      expect.objectContaining({
        slug: 'code-review',
        name: 'Payments review',
        size: REVIEW_ROW.size,
      }),
    );
  });

  it('keeps a saved slug that predates the slug rule', async () => {
    const { dialog, onSaved } = renderWizard({ ...REVIEW_ROW, slug: 'Legacy Env' });
    expect(continueButton(dialog)).toBeEnabled();
    goToStep(dialog, 'Review');
    fireEvent.click(dialog.getByRole('button', { name: 'Save changes' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(updateEnvironment).toHaveBeenCalledWith(
      'env-2',
      expect.objectContaining({ slug: 'Legacy Env' }),
    );
  });

  it('opens a saved size that matches no preset as Custom', () => {
    const { dialog } = renderWizard({
      ...REVIEW_ROW,
      size: { cpu: '3', memory: '6Gi', disk: '20Gi' },
    });
    goToStep(dialog, 'Size');
    expect(dialog.getByRole('radio', { name: 'Custom' })).toBeChecked();
    expect([value(dialog, 'CPU'), value(dialog, 'Memory'), value(dialog, 'Local disk')]).toEqual([
      '3',
      '6',
      '20',
    ]);
  });

  it('blocks saving an environment whose image is not valid', () => {
    const { dialog } = renderWizard(ROW);
    goToStep(dialog, 'Image');
    expect(dialog.getByText('Runs as root')).toBeInTheDocument();
    expect(continueButton(dialog)).toBeDisabled();
    goToStep(dialog, 'Review');
    expect(dialog.getByRole('button', { name: 'Save changes' })).toBeDisabled();

    goToStep(dialog, 'Image');
    choose(dialog, 'keelgate-base');
    goToStep(dialog, 'Review');
    expect(dialog.getByRole('button', { name: 'Save changes' })).toBeEnabled();
  });

  it('does not block the Identity step on an image it does not show', () => {
    const { dialog } = renderWizard(ROW);
    expect(continueButton(dialog)).toBeEnabled();
  });

  it('ignores typing in the locked slug', () => {
    const { dialog } = renderWizard(REVIEW_ROW);
    type(dialog, 'Slug', 'other');
    expect(value(dialog, 'Slug')).toBe('code-review');
  });

  it('reports an image that is not registered', () => {
    const { dialog } = renderWizard({ ...ROW, sandboxImage: 'acme-gone' });
    goToStep(dialog, 'Image');
    expect(dialog.getByText('acme-gone: Not registered in this tenant.')).toBeInTheDocument();
  });
});

describe('nameFromImage', () => {
  it.each([
    ['acme-go', 'Go'],
    ['keelgate-base', 'Base'],
    ['payments-node-browsers', 'Node browsers'],
    ['plain', 'Plain'],
  ])('names %s as %s', (image, name) => {
    expect(nameFromImage(image)).toBe(name);
  });
});

describe('stepForError', () => {
  it.each([
    ['invalid environment: size.memory "x" is not a quantity', 3],
    ['invalid environment: sandbox image "acme" is not registered', 1],
    ['invalid environment: sandbox image "acme-ops" is not valid: runs as root', 1],
    [
      'invalid environment: sandbox_image "A_B": a lowercase RFC 1123 label must consist of lower case alphanumeric characters',
      1,
    ],
    ['invalid environment: connectivity host "a b" is invalid', 4],
    ['invalid environment: connector "github" must list at least one action', 4],
    ['invalid environment: connector connection name must not be empty', 4],
    ['invalid environment: connectivity host "pypi.size.dev:443" is invalid', 4],
    ['invalid environment: environment name must not be empty', 0],
    ['environment slug already taken for this tenant', 0],
    ['invalid environment: slug cannot change after create', 0],
    ['name is required', 0],
    ['Network error: could not reach the server.', 6],
  ])('routes %s to step %i in an edit', (message, step) => {
    expect(stepForError(message, true)).toBe(step);
  });

  it.each([
    ['invalid environment: two services need one port: MySQL and MariaDB', 2],
    ['invalid environment: MongoDB is turned off', 2],
    ['invalid environment: Needs 14 GB of memory with its software', 3],
    ['invalid environment: variable TOKEN is set twice', 5],
    ['invalid environment: the setup script is not text', 5],
  ])('routes %s to step %i', (message, step) => {
    expect(stepForError(message, false)).toBe(step);
  });

  it('routes a name that is taken to the review of a new environment', () => {
    expect(stepForError('environment slug already taken for this tenant', false)).toBe(6);
  });
});

describe('EnvironmentWizard suggestions', () => {
  beforeEach(() => {
    createEnvironment.mockReset().mockResolvedValue({ environment: null, error: null });
  });

  it('adds suggested software to what is chosen', async () => {
    suggestions.push(
      { sandboxImage: 'acme-go', software: [{ name: 'postgresql' }] },
      { software: [{ name: 'redis' }] },
    );
    const { dialog, onSaved } = renderWizard(null);
    onward(dialog, TO_SOFTWARE);
    const apply = () => fireEvent.click(dialog.getByRole('button', { name: 'Apply a suggestion' }));
    apply();
    apply();
    onward(dialog, 6 - TO_SOFTWARE);
    type(dialog, 'Name', 'Shop');
    fireEvent.click(dialog.getByRole('button', { name: 'Create environment' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    const sent = createEnvironment.mock.calls[0]![0] as {
      sandbox_image: string;
      software: { name: string }[];
    };
    expect(sent.sandbox_image).toBe('acme-go');
    expect(sent.software.map((s) => s.name)).toEqual(['postgresql', 'redis']);
  });
});

describe('repositories of a connection', () => {
  it('does not save while Selected has no repository', () => {
    render(
      <TooltipProvider>
        <EnvironmentWizard
          environment={{
            ...REVIEW_ROW,
            connectors: [{ connection: 'github', actions: ['contents:read'], resources: [] }],
          }}
          environments={[]}
          connections={[]}
          images={IMAGES}
          sizes={null}
          catalog={null}
          onClose={vi.fn()}
          onSaved={vi.fn()}
        />
      </TooltipProvider>,
    );
    fireEvent.click(screen.getByRole('button', { name: /Review/ }));
    expect(screen.getByRole('button', { name: 'Save changes' })).toBeDisabled();
    expect(
      screen.getByText('Add a repository under github, or choose all of them.'),
    ).toBeInTheDocument();
  });
});

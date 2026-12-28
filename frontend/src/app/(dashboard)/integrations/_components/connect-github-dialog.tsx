'use client';

/** @tier 3 — integrations-scoped. Starts creating a GitHub App and sends the person to GitHub. */

import { useId, useState } from 'react';
import {
  Alert,
  Button,
  FactList,
  Form,
  FormField,
  Grid,
  Input,
  Modal,
  ModalBody,
  ModalColumns,
  ModalFooter,
  ModalHeader,
  RadioCard,
  RadioGroup,
  Stack,
  Text,
} from '@keelgate/hades';
import { useIsDesktop } from '@keelgate/components';
import { useBrand } from '@keelgate/theme/brand-provider';
import type { IntegrationSetup } from '@keelgate/shared/api';
import { cancelIntegrationSetup, startGithubSetup } from '../_services/integrations-api';
import { APP_PERMISSIONS, integrationNameProblem, organizationProblem } from '../_utils/github';
import { postManifest } from '../_utils/leave';

type Owner = 'organization' | 'personal';

const OWNERS: { value: Owner; title: string; description: string }[] = [
  {
    value: 'organization',
    title: 'An organization',
    description: 'The app belongs to the organization and works on its repositories.',
  },
  {
    value: 'personal',
    title: 'My own account',
    description: 'The app belongs to you and works on your repositories.',
  },
];

interface ConnectGithubDialogProps {
  onClose: () => void;
  /** An unfinished setup that this one replaces: GitHub never returned from it. */
  replaces?: IntegrationSetup;
}

export function ConnectGithubDialog({ onClose, replaces }: ConnectGithubDialogProps) {
  const isDesktop = useIsDesktop();
  const size = isDesktop ? 'sm' : 'lg';
  const { productName } = useBrand();
  const formId = useId();
  const [name, setName] = useState(replaces?.name ?? 'github');
  const [owner, setOwner] = useState<Owner>(
    replaces && !replaces.organization ? 'personal' : 'organization',
  );
  const [organization, setOrganization] = useState(replaces?.organization ?? '');
  const [submitted, setSubmitted] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const problems = {
    name: integrationNameProblem(name),
    organization: owner === 'organization' ? organizationProblem(organization.trim()) : null,
  };
  const shown = (problem: string | null) => (submitted && problem ? { error: problem } : {});

  function fail(message: string) {
    setBusy(false);
    setError(message);
  }

  async function start() {
    setSubmitted(true);
    if (busy || problems.name || problems.organization) return;
    setBusy(true);
    setError(null);
    if (replaces) {
      // The old setup holds the name. One that is already gone holds nothing.
      const cancelled = await cancelIntegrationSetup(replaces.id);
      if (!cancelled.ok && cancelled.status !== 404) return fail(cancelled.message);
    }
    const res = await startGithubSetup({
      name,
      organization: owner === 'organization' ? organization.trim() : '',
    });
    if (!res.ok) return fail(res.message);
    // The button stays disabled: the browser is leaving for GitHub.
    if (!postManifest(res.data.github_url, res.data.manifest)) {
      fail('The address of GitHub is not safe to open. Ask the operator to check the setting.');
    }
  }

  return (
    <Modal open onClose={onClose} size="wide" dismissOnOutsideClick={false}>
      <ModalHeader
        title="Connect GitHub"
        description={`${productName} creates a GitHub App for you. There is nothing to copy.`}
      />
      <ModalBody flushY>
        <ModalColumns>
          <Stack gap="comfortable">
            {/* Outside the form: inside one, the radio group also sends a click to its card. */}
            <RadioGroup
              aria-label="Owner of the app"
              value={owner}
              onValueChange={(value) => setOwner(value as Owner)}
            >
              <Grid gap="snug">
                {OWNERS.map((choice) => (
                  <RadioCard
                    key={choice.value}
                    value={choice.value}
                    selected={owner === choice.value}
                    onSelect={(value) => setOwner(value as Owner)}
                    title={choice.title}
                    description={choice.description}
                  />
                ))}
              </Grid>
            </RadioGroup>

            <Form
              id={formId}
              aria-label="Connect GitHub"
              gap="comfortable"
              noValidate
              onSubmit={(e) => {
                e.preventDefault();
                void start();
              }}
            >
              {owner === 'organization' && (
                <FormField
                  label="Organization on GitHub"
                  hint="The name in the address, as in github.com/acme."
                  {...shown(problems.organization)}
                >
                  <Input
                    mono
                    value={organization}
                    onChange={(e) => setOrganization(e.target.value)}
                  />
                </FormField>
              )}
              <FormField
                label="Name"
                hint={`How ${productName} calls this integration. It cannot be changed later.`}
                {...shown(problems.name)}
              >
                <Input mono value={name} onChange={(e) => setName(e.target.value)} />
              </FormField>
            </Form>
          </Stack>
          <Stack gap="comfortable">
            <Stack gap="snug">
              <Text size="supporting" weight="emphasis">
                What the app may do on the repositories you choose
              </Text>
              <FactList facts={APP_PERMISSIONS} stacked={!isDesktop} />
            </Stack>

            <Stack gap="tight">
              <Text size="supporting" weight="emphasis">
                What happens next
              </Text>
              <Text size="supporting" color="muted">
                1. GitHub opens. Check the name of the app and create it.
              </Text>
              <Text size="supporting" color="muted">
                2. Choose the repositories the app may work on.
              </Text>
              <Text size="supporting" color="muted">
                3. You come back here, and {productName} finishes the connection by itself.
              </Text>
              <Text size="supporting" color="muted">
                If you are not an owner of the organization, an owner may have to approve the app.
                GitHub sends events to this server, so it refuses the app when the server cannot be
                reached from the internet.
              </Text>
            </Stack>

            {replaces && (
              <Text size="supporting" color="muted">
                This replaces the unfinished setup {replaces.name}. If GitHub already created an app
                for it, that app stays on GitHub until you delete it there.
              </Text>
            )}
          </Stack>
        </ModalColumns>
        {error && <Alert variant="error">{error}</Alert>}
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size={size} onClick={onClose} disabled={busy}>
          Cancel
        </Button>
        <Button type="submit" form={formId} size={size} disabled={busy}>
          {busy ? 'Opening GitHub…' : 'Continue to GitHub'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

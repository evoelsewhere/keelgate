'use client';

/** @tier 3 — skills/drafts-scoped. How the chosen skills are stored, then the accept. */

import { useId, useState } from 'react';
import {
  Alert,
  Button,
  Checkbox,
  Form,
  FormField,
  Input,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  SegmentedControl,
  Stack,
  Text,
  ToggleRow,
} from '@keelgate/hades';
import type { AcceptSkillDraftResponse, MarketplaceOrigin, SkillDraft } from '@keelgate/shared/api';
import { plural } from '../../../_components/skill-format';
import { acceptDraft } from '../../../_services/sources-api';
import { isBundleSlug, slugFromName, slugText } from '../../../_types';
import {
  chosenPlugins,
  chosenSkills,
  duplicateNames,
  MAX_BUNDLE_SKILLS,
  type Accepted,
  type Selection,
} from '../../../_utils/selection';

export const OUTSIDE_WARNING =
  'Skills and plugins tell an agent what to do, and may hold programs it can run. Read them before you import.';

interface Props {
  draft: SkillDraft;
  selection: Selection;
  /** The programs ticked "Accept now". */
  accepted: Accepted;
  onClose: () => void;
  onAccepted: (result: AcceptSkillDraftResponse) => void;
  /** The preview is gone. */
  onExpired: () => void;
}

export function ImportDialog({
  draft,
  selection,
  accepted,
  onClose,
  onAccepted,
  onExpired,
}: Props) {
  const formId = useId();
  const upload = draft.kind === 'upload';
  const created = !draft.source.exists && !upload;
  const skills = chosenSkills(draft, selection);
  const [name, setName] = useState(draft.source.name);
  const [slug, setSlug] = useState(draft.source.slug);
  const [origin, setOrigin] = useState<MarketplaceOrigin>(draft.source.origin);
  const [follow, setFollow] = useState(false);
  const [bundle, setBundle] = useState(false);
  const [bundleName, setBundleName] = useState('');
  const [submitted, setSubmitted] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const plugins = chosenPlugins(draft, selection, accepted);
  // Plugins that bring more than skills are counted as plugins; their programs are told apart.
  const whole = draft.plugins.filter(
    (p) => p.plugin && p.components?.length && selection[p.name]?.whole,
  );
  const inWhole = new Set(whole.flatMap((p) => p.skills.map((s) => s.path)));
  const loose = skills.filter((s) => !inWhole.has(s.path)).length;
  const what = [
    ...(whole.length ? [plural(whole.length, 'plugin')] : []),
    ...(loose || !whole.length ? [plural(loose, 'skill')] : []),
  ].join(', ');
  const programs = whole.flatMap((p) => (p.components ?? []).filter((c) => c.acceptance));
  const acceptedCount = plugins.reduce((sum, p) => sum + (p.programs?.length ?? 0), 0);
  const off = programs.length - acceptedCount;
  const pluginBundles = plugins
    .filter((p) => {
      const choice = selection[p.name];
      return choice?.whole && choice.bundle && draft.plugins.find((d) => d.name === p.name)?.plugin;
    })
    .map((p) => p.name);
  const duplicates = duplicateNames(draft, selection);
  const bundleSlug = slugFromName(bundleName);
  const tooMany = skills.length > MAX_BUNDLE_SKILLS;

  const problems = {
    name: created && !name.trim() ? 'Enter a name.' : null,
    slug: created && !isBundleSlug(slug) ? 'Use lowercase letters, digits and hyphens.' : null,
    bundle: bundle && !isBundleSlug(bundleSlug) ? 'Enter a name for the bundle.' : null,
  };
  const shown = (problem: string | null) => (submitted && problem ? { error: problem } : {});

  async function accept() {
    setSubmitted(true);
    if (saving || Object.values(problems).some(Boolean)) return;
    setSaving(true);
    setError(null);
    const res = await acceptDraft(draft.id, {
      ...(created && { name: name.trim(), slug }),
      ...(!upload && { origin, follow: origin === 'internal' && follow }),
      plugins,
      ...(bundle && !tooMany && { bundle: { slug: bundleSlug, name: bundleName.trim() } }),
    });
    if (res.error) {
      setSaving(false);
      if (res.error.status === 404) onExpired();
      else setError(res.error.message);
      return;
    }
    onAccepted(res.data);
  }

  const verb = upload ? 'Upload' : 'Import';
  return (
    <Modal
      open
      onClose={saving ? () => undefined : onClose}
      size="lg"
      dismissOnOutsideClick={false}
    >
      <ModalHeader
        title={`${verb} ${what}`}
        {...(draft.source.exists &&
          !upload && { description: `Adds to the source ${draft.source.name}.` })}
      />
      <ModalBody>
        <Form
          id={formId}
          aria-label={verb}
          gap="comfortable"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            void accept();
          }}
        >
          {created && (
            <>
              <FormField label="Name" {...shown(problems.name)}>
                <Input value={name} onChange={(e) => setName(e.target.value)} />
              </FormField>
              <FormField
                label="Slug"
                hint="Names the source in addresses. It cannot be changed later."
                {...shown(problems.slug)}
              >
                <Input mono value={slug} onChange={(e) => setSlug(slugText(e.target.value))} />
              </FormField>
            </>
          )}

          {!upload && (
            <Stack gap="snug" align="start">
              <Text size="supporting" weight="emphasis">
                Who writes these skills
              </Text>
              <SegmentedControl
                aria-label="Who writes these skills"
                value={origin}
                onChange={(v) => setOrigin(v as MarketplaceOrigin)}
                options={[
                  { value: 'external', label: 'Someone else' },
                  { value: 'internal', label: 'My organization' },
                ]}
              />
              {origin === 'external' && (
                <Text size="caption" color="status-degraded">
                  {OUTSIDE_WARNING}
                </Text>
              )}
            </Stack>
          )}
          {!upload && origin === 'internal' && (
            <ToggleRow
              label="Follow the branch"
              description="New commits are accepted without a person."
              checked={follow}
              onChange={setFollow}
            />
          )}

          {programs.length > 0 && (
            <Text size="supporting" color="muted">
              {[
                ...(acceptedCount
                  ? [`${plural(acceptedCount, 'program')} can run once you import.`]
                  : []),
                ...(off
                  ? [
                      `${plural(off, 'program')} ${off === 1 ? 'stays' : 'stay'} off until accepted.`,
                    ]
                  : []),
              ].join(' ')}
            </Text>
          )}
          {pluginBundles.length > 0 && (
            <Text size="supporting" color="muted">
              Makes a bundle of each of: {pluginBundles.join(', ')}.
            </Text>
          )}
          {skills.length > 1 && (
            <Stack gap="snug">
              <Checkbox checked={bundle && !tooMany} disabled={tooMany} onChange={setBundle}>
                <Text as="span" size="supporting">
                  Make one bundle of all {skills.length} skills
                </Text>
              </Checkbox>
              {tooMany && (
                <Text size="caption" color="subtle">
                  A bundle holds at most {MAX_BUNDLE_SKILLS} skills.
                </Text>
              )}
              {bundle && !tooMany && (
                <>
                  <FormField
                    label="Bundle name"
                    {...(bundleSlug && { hint: `Slug: ${bundleSlug}` })}
                    {...shown(problems.bundle)}
                  >
                    <Input value={bundleName} onChange={(e) => setBundleName(e.target.value)} />
                  </FormField>
                  {duplicates.length > 0 && (
                    <Text size="caption" color="status-degraded">
                      The bundle would hold two skills with the same name: {duplicates.join(', ')}.
                    </Text>
                  )}
                </>
              )}
            </Stack>
          )}

          {error && (
            <Alert variant="error">
              <Text size="supporting">{error}</Text>
            </Alert>
          )}
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size="sm" onClick={onClose} disabled={saving}>
          Cancel
        </Button>
        <Button type="submit" form={formId} size="sm" disabled={saving}>
          {saving ? 'Saving…' : verb}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

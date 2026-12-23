'use client';

/** @tier 3 — catalogs/drafts-scoped. An update: what it adds, changes and removes, taken whole. */

import { useState } from 'react';
import Link from 'next/link';
import { Alert, Button, Stack, Text } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { AcceptSkillDraftResponse, SkillDraft, SkillDraftPlugin } from '@keelgate/shared/api';
import { plural } from '../../../_components/skill-format';
import { acceptDraft } from '../../../_services/sources-api';
import { acceptedPrograms, type Accepted } from '../../../_utils/selection';
import { UpdatePlugin } from './update-plugin';

/** Above this many changed files, they start closed. */
const OPEN_UP_TO = 10;

interface Props {
  draft: SkillDraft;
  errors: Readonly<Record<string, string>>;
  retry: (name: string) => void;
  canWrite: boolean;
  onAccepted: (result: AcceptSkillDraftResponse) => void;
  onExpired: () => void;
}

const touched = (plugin: SkillDraftPlugin) =>
  plugin.skills.some((s) => s.status !== 'unchanged') ||
  plugin.status === 'changed' ||
  plugin.status === 'new' ||
  !!plugin.changes?.length;

export function UpdateView({ draft, errors, retry, canWrite, onAccepted, onExpired }: Props) {
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [accepted, setAccepted] = useState<Accepted>({});
  const skills = draft.plugins.flatMap((p) => p.skills);
  const count = (status: string) => skills.filter((s) => s.status === status).length;
  const summary = [
    [count('new'), 'added'],
    [count('changed'), 'changed'],
    [count('removed'), 'removed'],
    [count('unchanged'), 'unchanged'],
  ]
    .filter(([n]) => n)
    .map(([n, word]) => `${n} ${word}`)
    .join(', ');
  const moved = draft.plugins.some(touched);
  const fileCount = draft.plugins.reduce(
    (sum, p) => sum + (p.changes?.length ?? 0) + p.skills.reduce((n, s) => n + s.changes.length, 0),
    0,
  );
  const programs = draft.plugins.flatMap((p) => {
    const chosen = acceptedPrograms(p, accepted[p.name]);
    return chosen.length ? [{ name: p.name, programs: chosen }] : [];
  });
  const accepting = programs.reduce((sum, p) => sum + p.programs.length, 0);

  async function accept() {
    setSaving(true);
    setError(null);
    const res = await acceptDraft(draft.id, programs.length ? { plugins: programs } : {});
    if (res.error) {
      setSaving(false);
      if (res.error.status === 404) onExpired();
      else setError(res.error.message);
      return;
    }
    onAccepted(res.data);
  }

  return (
    <>
      <Text size="supporting" color="muted">
        {moved
          ? summary
            ? `Skills: ${summary}.`
            : 'No skill changed. Other parts of the plugins did.'
          : 'No skill changed. Accepting records the new commit of the source.'}
      </Text>
      {draft.plugins.map((plugin) => {
        const failed = errors[plugin.name];
        if (!touched(plugin) && !plugin.warnings.length && !failed) return null;
        return (
          <Stack key={plugin.name} gap="snug" align="stretch">
            {failed && (
              <Alert variant="error">
                <Stack gap="snug" align="start">
                  <Text size="supporting">The changed lines could not be read. {failed}</Text>
                  <Button variant="outline" size="sm" onClick={() => retry(plugin.name)}>
                    Try again
                  </Button>
                </Stack>
              </Alert>
            )}
            <UpdatePlugin
              draft={draft}
              plugin={plugin}
              accepted={accepted[plugin.name] ?? []}
              onAccept={(id, on) =>
                setAccepted((prev) => {
                  const rest = (prev[plugin.name] ?? []).filter((x) => x !== id);
                  return { ...prev, [plugin.name]: on ? [...rest, id] : rest };
                })
              }
              {...(!canWrite && { refused: 'Accepting needs the skills:write permission.' })}
              openChanges={fileCount <= OPEN_UP_TO}
            />
          </Stack>
        );
      })}
      {error && (
        <Alert variant="error">
          <Text size="supporting">{error}</Text>
        </Alert>
      )}
      <Stack direction="horizontal" align="center" gap="snug" wrap>
        <Button size="sm" disabled={saving || !canWrite} onClick={() => void accept()}>
          {saving ? 'Saving…' : 'Accept update'}
        </Button>
        <Button variant="ghost" size="sm" asChild>
          <Link href={APP_ROUTES.catalogs.source(draft.source.slug)}>Leave it</Link>
        </Button>
        {accepting > 0 && (
          <Text size="caption" color="muted">
            Accepts {plural(accepting, 'program')} too.
          </Text>
        )}
        {!canWrite && (
          <Text size="caption" color="muted">
            Accepting needs the skills:write permission.
          </Text>
        )}
      </Stack>
    </>
  );
}

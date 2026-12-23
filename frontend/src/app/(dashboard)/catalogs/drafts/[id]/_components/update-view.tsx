'use client';

/** @tier 3 — skills/drafts-scoped. An update: what it adds, changes and removes, taken whole. */

import { useState } from 'react';
import Link from 'next/link';
import { Alert, Button, Card, CardHeader, Stack, Text } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { AcceptSkillDraftResponse, SkillDraft } from '@keelgate/shared/api';
import { acceptDraft } from '../../../_services/sources-api';
import { partLine } from '../../../_types/sources';
import { SkillPreview } from './skill-preview';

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

export function UpdateView({ draft, errors, retry, canWrite, onAccepted, onExpired }: Props) {
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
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
  const moved = skills.some((s) => s.status !== 'unchanged');
  const openChanges = skills.reduce((n, s) => n + s.changes.length, 0) <= OPEN_UP_TO;

  async function accept() {
    setSaving(true);
    setError(null);
    const res = await acceptDraft(draft.id, {});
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
          ? `Skills: ${summary}.`
          : 'No skill changed. Accepting records the new commit of the source.'}
      </Text>
      {draft.plugins.map((plugin) => {
        const changed = plugin.skills.filter((s) => s.status !== 'unchanged');
        const failed = errors[plugin.name];
        if (!changed.length && !plugin.warnings.length && !failed) return null;
        return (
          <Card key={plugin.name} column divide>
            <CardHeader
              compact
              title={plugin.plugin ? plugin.name : 'Skills'}
              {...(plugin.leftOut.length > 0 && {
                description: `Not imported: ${plugin.leftOut.map(partLine).join('; ')}`,
              })}
            />
            {(plugin.warnings.length > 0 || failed) && (
              <Stack gap="snug" align="start" paddingInline="comfortable" paddingBlock="cozy">
                {plugin.warnings.map((w) => (
                  <Text key={w} size="caption" color="status-degraded">
                    {w}
                  </Text>
                ))}
                {failed && (
                  <>
                    <Text size="caption" color="status-error">
                      The changed lines could not be read. {failed}
                    </Text>
                    <Button variant="outline" size="sm" onClick={() => retry(plugin.name)}>
                      Try again
                    </Button>
                  </>
                )}
              </Stack>
            )}
            {changed.map((skill) => (
              <SkillPreview
                key={skill.path}
                draftId={draft.id}
                plugin={plugin.name}
                skill={skill}
                showStatus
                openChanges={openChanges}
              />
            ))}
          </Card>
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
        {!canWrite && (
          <Text size="caption" color="muted">
            Accepting needs the skills:write permission.
          </Text>
        )}
      </Stack>
    </>
  );
}

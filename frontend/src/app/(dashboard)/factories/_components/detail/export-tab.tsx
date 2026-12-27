'use client';

/** @tier 3: factories-scoped. The tab Repository of a factory that has none yet: the way into one, and a copy of its files. */

import { useState, type ReactNode } from 'react';
import Link from 'next/link';
import { Alert, Anchor, Button, Card, CardContent, Stack, Text } from '@keelgate/hades';
import { TimeAgo } from '@keelgate/components';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type { Factory, FactoryExport } from '@keelgate/shared/api';
import { cancelExport } from '../../_services/factories-api';
import { ExportDialog } from './export-dialog';

function Offer({ title, says, action }: { title: string; says: ReactNode; action: ReactNode }) {
  return (
    <Card>
      <CardContent padded>
        <Stack
          direction={{ base: 'vertical', md: 'horizontal' }}
          justify="between"
          align="start"
          gap="cozy"
        >
          <Stack gap="tight" minWidth="none">
            <Text size="supporting" weight="emphasis">
              {title}
            </Text>
            <Text size="caption" color="muted" style={{ overflowWrap: 'anywhere' }}>
              {says}
            </Text>
          </Stack>
          <Stack shrink>{action}</Stack>
        </Stack>
      </CardContent>
    </Card>
  );
}

const PullRequest = ({ of }: { of: FactoryExport }) => (
  <Anchor href={of.url} target="_blank" rel="noopener noreferrer">
    {of.repository}#{of.number}
  </Anchor>
);

export function ExportTab({ factory, onChanged }: { factory: Factory; onChanged: () => void }) {
  const [exporting, setExporting] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const known = factory.export;
  const open = known?.state === 'open' ? known : undefined;

  async function stop() {
    setBusy(true);
    setProblem(null);
    const res = await cancelExport(factory.id);
    setBusy(false);
    if (res.ok) onChanged();
    else setProblem(res.message);
  }

  return (
    <Stack gap="comfortable" maxWidth="document">
      {known?.state === 'closed' && (
        <Alert variant="info">
          <PullRequest of={known} /> was closed without a merge, so the factory stays here.
        </Alert>
      )}
      {open ? (
        <Offer
          title="Waiting for a merge"
          says={
            <>
              Once <PullRequest of={open} /> is merged into {open.branch}, the factory follows that
              branch. Its people, limits and runs stay. {open.opened_by.name || 'Someone'} opened it{' '}
              <TimeAgo at={open.opened_at} />.
            </>
          }
          action={
            <Button variant="outline" size="sm" disabled={busy} onClick={() => void stop()}>
              {busy ? 'Stopping…' : 'Stop waiting'}
            </Button>
          }
        />
      ) : (
        <Offer
          title="Keep it in a repository"
          says="Its agents, triggers and environments become files that you review like code. A pull request adds them, and the factory follows the branch once that is merged."
          action={
            <Button size="sm" onClick={() => setExporting(true)}>
              Export to a repository
            </Button>
          }
        />
      )}
      {open?.error && <Alert variant="warning">{open.error}</Alert>}
      {problem && <Alert variant="error">{problem}</Alert>}
      <Offer
        title="Download the files"
        says="The same files as a ZIP, to look at or to import on another install. The credentials of connections stay here."
        action={
          <Button variant="outline" size="sm" asChild>
            <Link
              href={ApiRoute.factories.archive(factory.id)}
              prefetch={false}
              download="factory.zip"
            >
              Download
            </Link>
          </Button>
        }
      />
      {exporting && (
        <ExportDialog
          factory={factory}
          onClose={() => setExporting(false)}
          onOpened={() => {
            setExporting(false);
            onChanged();
          }}
        />
      )}
    </Stack>
  );
}

'use client';

/** @tier 3: factories-scoped. The tab Repository of a factory that has none yet: the way into one, and a copy of its files. */

import { useState, type ReactNode } from 'react';
import { Alert, Anchor, Button, Card, CardContent, Stack, Text } from '@keelgate/hades';
import { TimeAgo } from '@keelgate/components';
import type { Factory, FactoryExport } from '@keelgate/shared/api';
import { sentence } from '../../_lib/repository-import';
import { cancelExport, readArchive } from '../../_services/factories-api';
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
          <Stack gap="tight" minWidth="none" maxWidth="prose">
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
  const [downloading, setDownloading] = useState(false);
  const [notDownloaded, setNotDownloaded] = useState<string | null>(null);
  const empty = factory.agents.length + factory.triggers.length === 0;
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

  async function download() {
    setDownloading(true);
    setNotDownloaded(null);
    const res = await readArchive(factory.id);
    setDownloading(false);
    if ('error' in res) return setNotDownloaded(sentence(res.error));
    const url = URL.createObjectURL(res.zip);
    const link = document.createElement('a');
    link.href = url;
    link.download = 'factory.zip';
    link.click();
    URL.revokeObjectURL(url);
  }

  return (
    <Stack gap="comfortable">
      {known?.state === 'closed' && (
        <Alert variant="info">
          <Text size="supporting" style={{ overflowWrap: 'anywhere' }}>
            <PullRequest of={known} /> was closed without a merge, so the factory stays here.
          </Text>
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
        says={
          empty
            ? 'There is nothing to download until the factory has an agent or a trigger.'
            : 'The same files as a ZIP, to look at or to import on another install. The credentials of connections stay here.'
        }
        action={
          <Button
            variant="outline"
            size="sm"
            disabled={empty || downloading}
            onClick={() => void download()}
          >
            {downloading ? 'Downloading…' : 'Download'}
          </Button>
        }
      />
      {notDownloaded && <Alert variant="error">{notDownloaded}</Alert>}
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

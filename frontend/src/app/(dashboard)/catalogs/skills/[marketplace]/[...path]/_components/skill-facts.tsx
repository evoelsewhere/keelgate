'use client';

/**
 * @tier 3 — skills/[marketplace]/[...path]-scoped. What SKILL.md sets, what it names, and what of the
 * folder was left out.
 */

import { useState } from 'react';
import {
  Button,
  Card,
  CardContent,
  CardHeader,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  FactList,
  Icon,
  Stack,
  StatusDot,
  Text,
} from '@keelgate/hades';
import type { SkillFrontmatterEntry, SkillOmittedFile, SkillReference } from '@keelgate/shared/api';

const WRAP = { overflowWrap: 'anywhere' } as const;

export function SkillFrontmatterCard({ entries }: { entries: SkillFrontmatterEntry[] }) {
  return (
    <Card>
      <CardHeader compact title="Frontmatter" description="As the author wrote it." divider />
      <CardContent padded>
        <FactList facts={entries.map(({ key, value }) => ({ label: key, value, mono: true }))} />
      </CardContent>
    </Card>
  );
}

const STATE = {
  ok: { dot: 'healthy', word: 'Found' },
  missing: { dot: 'error', word: 'Missing: no such file' },
  outside: { dot: 'error', word: 'Broken: outside the skill folder' },
} as const;

function Reference({
  reference,
  onShow,
}: {
  reference: SkillReference;
  onShow: (reference: SkillReference) => void;
}) {
  return (
    <Stack gap="tight" align="start" minWidth="none">
      <Text size="supporting" mono style={WRAP}>
        {reference.path}
      </Text>
      <Stack direction="horizontal" align="center" gap="snug" wrap>
        <StatusDot status={STATE[reference.status].dot} size="sm" />
        <Text as="span" size="caption" color="muted">
          {STATE[reference.status].word}
        </Text>
        <Button
          variant="ghost"
          size="xs"
          aria-label={`Show ${reference.from} line ${reference.line}, which names ${reference.path}`}
          onClick={() => onShow(reference)}
        >
          {reference.from}, line {reference.line}
        </Button>
      </Stack>
    </Stack>
  );
}

/** The broken ones are what someone has to act on; the found ones stay folded. */
export function SkillReferencesCard({
  references,
  onShow,
}: {
  references: SkillReference[];
  onShow: (reference: SkillReference) => void;
}) {
  const [open, setOpen] = useState(false);
  const broken = references.filter((r) => r.status !== 'ok');
  const found = references.filter((r) => r.status === 'ok');
  const row = (reference: SkillReference) => (
    <Reference
      key={`${reference.from}:${reference.line}:${reference.path}`}
      reference={reference}
      onShow={onShow}
    />
  );
  return (
    <Card>
      <CardHeader
        compact
        title="References"
        description={
          broken.length
            ? `${broken.length} of ${references.length} broken`
            : 'Every file the Markdown names is there.'
        }
        divider
      />
      <CardContent padded>
        <Stack gap="cozy" align="stretch">
          {broken.map(row)}
          {found.length > 0 && (
            <Collapsible open={open} onOpenChange={setOpen}>
              <Stack gap="cozy" align="stretch">
                <Stack direction="horizontal">
                  <CollapsibleTrigger asChild>
                    <Button variant="muted" size="xs">
                      <Icon name="chevron-right" size="xs" rotate={open ? 90 : 0} label="" />
                      {found.length} found
                    </Button>
                  </CollapsibleTrigger>
                </Stack>
                <CollapsibleContent>
                  <Stack gap="cozy" align="stretch">
                    {found.map(row)}
                  </Stack>
                </CollapsibleContent>
              </Stack>
            </Collapsible>
          )}
        </Stack>
      </CardContent>
    </Card>
  );
}

export function SkillOmittedCard({ omitted }: { omitted: SkillOmittedFile[] }) {
  return (
    <Card>
      <CardHeader
        compact
        title="Left out"
        description="An agent does not get these files."
        divider
      />
      <CardContent padded>
        <Stack gap="cozy">
          {omitted.map((file) => (
            <Stack key={file.path} gap="tight">
              <Text size="supporting" mono style={WRAP}>
                {file.path}
              </Text>
              <Text size="caption" color="muted">
                {file.reason}
              </Text>
            </Stack>
          ))}
        </Stack>
      </CardContent>
    </Card>
  );
}

'use client';

/**
 * @tier 3 · agents/[slug]-scoped. The cases of an agent: how far the folder of each is, what checks
 * it, and what the reader may do with it.
 */

import { useState } from 'react';
import Link from 'next/link';
import {
  Alert,
  Anchor,
  Badge,
  Button,
  Card,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  ConfirmDialog,
  EmptyState,
  Icon,
  List,
  ListItem,
  Stack,
  Text,
} from '@keelgate/hades';
import { LocalTime } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing/routes';
import type { EvalCase, EvalsResponse } from '@keelgate/shared/api';
import { plural } from '@keelgate/utils';
import { TabSection } from '../../_components/tab-section';
import { FOLDER_WORDS } from '../../_lib/eval-words';
import { evalFailure, prepareCase, removeCase } from '../_services/evals-api';
import { EvalCaseEditor } from './eval-case-editor';

const WRAP = { overflowWrap: 'anywhere' } as const;

function Block({ label, text, mono = false }: { label: string; text: string; mono?: boolean }) {
  return (
    <Stack gap="tight" minWidth="none">
      <Text size="caption" color="muted">
        {label}
      </Text>
      <Text
        size={mono ? 'caption' : 'supporting'}
        mono={mono}
        preserveWhitespace
        style={{ ...WRAP, lineHeight: 1.6 }}
      >
        {text}
      </Text>
    </Stack>
  );
}

/** What the case holds, for those who may not open its form too. */
function Content({ c }: { c: EvalCase }) {
  return (
    <Stack gap="comfortable" paddingTop="snug">
      <Block label="First message" text={c.message} />
      {c.prepare_command && <Block label="Prepare command" text={c.prepare_command} mono />}
      <Block label="Check command" text={c.check_command} mono />
      {c.questions.length > 0 && (
        <Stack gap="tight">
          <Text size="caption" color="muted">
            Questions
          </Text>
          <List gap="tight">
            {c.questions.map((q) => (
              <ListItem key={q.question}>
                <Text size="supporting" style={WRAP}>
                  {q.question}{' '}
                  <Text as="span" size="supporting" color="muted">
                    Right answer: {q.expect ? 'yes' : 'no'}
                  </Text>
                </Text>
              </ListItem>
            ))}
          </List>
        </Stack>
      )}
    </Stack>
  );
}

function RunLink({ slug, runId, children }: { slug: string; runId: string; children: string }) {
  return (
    <Anchor asChild size="sm">
      <Link href={APP_ROUTES.agents.run(slug, runId)} prefetch={false}>
        {children}
      </Link>
    </Anchor>
  );
}

function Folder({ c, slug }: { c: EvalCase; slug: string }) {
  const folder = FOLDER_WORDS[c.folder];
  return (
    <Stack gap="snug">
      <Stack direction="horizontal" align="center" gap="snug" wrap>
        <Badge variant={folder.tone} size="sm">
          {folder.label}
        </Badge>
        {c.folder === 'ready' && c.prepared_at && (
          <Text size="caption" color="muted">
            Prepared <LocalTime at={c.prepared_at} />
          </Text>
        )}
        {c.questions.length > 0 && (
          <Text size="caption" color="muted">
            {plural(c.questions.length, 'question', 'questions')}
          </Text>
        )}
        {c.folder_run_id && c.folder !== 'ready' && (
          <RunLink slug={slug} runId={c.folder_run_id}>
            Run that prepares it
          </RunLink>
        )}
        {c.from_run_id && (
          <RunLink slug={slug} runId={c.from_run_id}>
            Taken from a run
          </RunLink>
        )}
      </Stack>
      {c.folder === 'failed' && c.folder_error && (
        <Text
          size="caption"
          color="status-error"
          preserveWhitespace
          style={{ ...WRAP, lineHeight: 1.5 }}
        >
          {c.folder_error}
        </Text>
      )}
    </Stack>
  );
}

function CaseRow({
  c,
  slug,
  busy,
  problem,
  onEdit,
  onPrepare,
  onRemove,
}: {
  c: EvalCase;
  slug: string;
  busy: boolean;
  problem: string | undefined;
  /** All three are absent for a reader. */
  onEdit?: () => void;
  onPrepare?: () => void;
  onRemove?: () => void;
}) {
  const [open, setOpen] = useState(false);
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <Stack gap="snug" padding="comfortable" minWidth="none">
        <Text size="supporting" weight="emphasis" style={WRAP}>
          {c.name}
        </Text>
        <Folder c={c} slug={slug} />
        <Text size="caption" color="muted" truncate title={c.check_command}>
          Check:{' '}
          <Text as="span" size="caption" mono>
            {c.check_command}
          </Text>
        </Text>
        <Stack direction="horizontal" gap={{ base: 'none', md: 'snug' }} wrap>
          <CollapsibleTrigger asChild>
            <Button variant="ghost" size="sm" aria-label={`${open ? 'Hide' : 'Show'} ${c.name}`}>
              {open ? 'Hide' : 'Show'}
              <Icon name={open ? 'chevron-up' : 'chevron-down'} size="2xs" />
            </Button>
          </CollapsibleTrigger>
          {onPrepare && (c.folder === 'failed' || c.folder === 'ready') && (
            <Button
              variant={c.folder === 'failed' ? 'outline' : 'ghost'}
              size="sm"
              disabled={busy}
              aria-label={`Prepare again: ${c.name}`}
              onClick={onPrepare}
            >
              Prepare again
            </Button>
          )}
          {onEdit && (
            <Button
              variant="ghost"
              size="sm"
              disabled={busy}
              aria-label={`Edit: ${c.name}`}
              onClick={onEdit}
            >
              Edit
            </Button>
          )}
          {onRemove && (
            <Button
              variant="ghost"
              size="sm"
              disabled={busy}
              aria-label={`Remove: ${c.name}`}
              onClick={onRemove}
            >
              Remove
            </Button>
          )}
        </Stack>
        {problem && <Alert variant="error">{problem}</Alert>}
        <CollapsibleContent>
          <Content c={c} />
        </CollapsibleContent>
      </Stack>
    </Collapsible>
  );
}

export function EvalCases({
  evals,
  agentTypeId,
  slug,
  reload,
}: {
  evals: EvalsResponse;
  agentTypeId: string;
  slug: string;
  reload: () => Promise<EvalsResponse | null>;
}) {
  const [editing, setEditing] = useState<EvalCase | 'new' | null>(null);
  const [removing, setRemoving] = useState<EvalCase | null>(null);
  const [removeError, setRemoveError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<{ id: string; message: string } | null>(null);
  const { cases } = evals;
  const mayChange = evals.can_write && evals.can_try;
  const full = cases.length >= evals.max_cases;

  async function prepare(c: EvalCase) {
    setBusy(true);
    setProblem(null);
    const res = await prepareCase(c.id);
    await reload();
    setBusy(false);
    if (!res.ok) setProblem({ id: c.id, message: evalFailure(res) });
  }

  async function remove() {
    if (!removing) return;
    setBusy(true);
    setRemoveError(null);
    const res = await removeCase(removing.id);
    setBusy(false);
    if (!res.ok) return setRemoveError(evalFailure(res));
    setRemoving(null);
    void reload();
  }

  const add = mayChange && (
    <Button variant="outline" size="sm" disabled={full} onClick={() => setEditing('new')}>
      <Icon name="plus" size="xs" />
      Add case
    </Button>
  );

  return (
    <TabSection
      title="Cases"
      {...(cases.length > 0 && {
        aside: `${cases.length} of ${evals.max_cases} at most`,
        action: add,
      })}
    >
      {cases.length === 0 ? (
        <EmptyState
          icon="flask"
          title="No cases yet"
          description="A case is a piece of work with a check that tells whether the agent did it right. 5 to 20 taken from real failures are a good start."
          action={add}
        />
      ) : (
        <Card>
          <List separator>
            {cases.map((c) => (
              <ListItem key={c.id}>
                <CaseRow
                  c={c}
                  slug={slug}
                  busy={busy}
                  problem={problem?.id === c.id ? problem.message : undefined}
                  {...(mayChange && {
                    onEdit: () => setEditing(c),
                    onPrepare: () => void prepare(c),
                    onRemove: () => setRemoving(c),
                  })}
                />
              </ListItem>
            ))}
          </List>
        </Card>
      )}
      {editing && (
        <EvalCaseEditor
          agentTypeId={agentTypeId}
          {...(editing !== 'new' && {
            evalCase: editing,
            onStale: async () => (await reload())?.cases.find((c) => c.id === editing.id) ?? null,
          })}
          onClose={() => setEditing(null)}
          onSaved={() => {
            setEditing(null);
            void reload();
          }}
        />
      )}
      <ConfirmDialog
        open={removing !== null}
        title="Remove this case?"
        description={`“${removing?.name ?? ''}” is left out of new comparisons. Those that used it keep their results.`}
        confirmLabel="Remove case"
        confirming={busy}
        error={removeError}
        onConfirm={() => void remove()}
        onClose={() => {
          setRemoving(null);
          setRemoveError(null);
        }}
      />
    </TabSection>
  );
}

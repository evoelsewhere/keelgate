'use client';

/**
 * @tier 3 · agents/[slug]-scoped. The Grades tab: the agent's Graders from `GradersList`, or one
 * Grader's `GraderPage` once picked, each read from the API.
 */

import { useState } from 'react';
import { Button, ConfirmDialog, EmptyState, Stack, Text } from '@keelgate/hades';
import { useAgentGrader, useAgentGraders } from '../_hooks/use-agent-graders';
import { graderFailure, removeGrader } from '../_services/grader-write-api';
import { GraderEditor } from './grader-editor';
import { GradersList } from './grader-list';
import { BackButton, GraderPage } from './grader-page';

function ReadError({
  title,
  message,
  onRetry,
}: {
  title: string;
  message: string;
  onRetry: () => void;
}) {
  return (
    <EmptyState
      icon="triangle-alert"
      title={title}
      description={message}
      action={
        <Button variant="outline" size="sm" onClick={onRetry}>
          Try again
        </Button>
      }
    />
  );
}

/** The Grader page, read from the API, with its change and delete where the caller may. */
function GraderRead({
  agentTypeId,
  name,
  slug,
  canEdit,
  onBack,
}: {
  agentTypeId: string;
  name: string;
  slug: string;
  canEdit: boolean;
  onBack: () => void;
}) {
  const { data, error, loading, reload } = useAgentGrader(agentTypeId, name);
  const [editing, setEditing] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [deleteError, setDeleteError] = useState<string | null>(null);

  async function remove() {
    setDeleting(true);
    setDeleteError(null);
    const res = await removeGrader(agentTypeId, name);
    setDeleting(false);
    if (!res.ok) return setDeleteError(graderFailure(res));
    onBack();
  }

  if (data)
    return (
      <>
        <GraderPage
          grader={data}
          slug={slug}
          onBack={onBack}
          {...(canEdit &&
            data.origin === 'console' && {
              onEdit: () => setEditing(true),
              onDelete: () => setConfirming(true),
            })}
        />
        {editing && (
          <GraderEditor
            agentTypeId={agentTypeId}
            grader={data}
            onClose={() => {
              setEditing(false);
              // A closed stale form leaves a stale page behind it.
              reload();
            }}
            onSaved={() => {
              setEditing(false);
              reload();
            }}
          />
        )}
        <ConfirmDialog
          open={confirming}
          title={`Delete ${name}?`}
          description="Its grades are deleted with it. This cannot be undone."
          confirmLabel="Delete Grader"
          confirming={deleting}
          error={deleteError}
          onConfirm={() => void remove()}
          onClose={() => {
            setConfirming(false);
            setDeleteError(null);
          }}
        />
      </>
    );
  return (
    <Stack gap="comfortable">
      <BackButton onBack={onBack} />
      {loading ? (
        <Text size="supporting" color="muted">
          Loading grader…
        </Text>
      ) : (
        <ReadError
          title="Grader did not load"
          message={error ?? 'Grader not found'}
          onRetry={reload}
        />
      )}
    </Stack>
  );
}

/** The Grades tab: every Grader, or one Grader once picked. */
export function AgentGradesTab({
  agentTypeId,
  slug,
  grader,
  onGrader,
}: {
  agentTypeId: string;
  slug: string;
  /** The open Grader's name; undefined for the list. */
  grader: string | undefined;
  onGrader: (name: string | undefined) => void;
}) {
  // The list also says whether the caller may change the open Grader.
  const { data, error, loading, reload } = useAgentGraders(agentTypeId);
  const [creating, setCreating] = useState(false);
  const canEdit = data?.can_edit === true;
  if (grader)
    return (
      <GraderRead
        key={grader}
        agentTypeId={agentTypeId}
        name={grader}
        slug={slug}
        canEdit={canEdit}
        onBack={() => {
          onGrader(undefined);
          reload();
        }}
      />
    );
  if (loading)
    return (
      <Text size="supporting" color="muted">
        Loading graders…
      </Text>
    );
  if (error) return <ReadError title="Graders did not load" message={error} onRetry={reload} />;
  return (
    <>
      <GradersList
        graders={data?.graders ?? []}
        onOpen={onGrader}
        {...(canEdit && { onNew: () => setCreating(true) })}
      />
      {creating && (
        <GraderEditor
          agentTypeId={agentTypeId}
          onClose={() => setCreating(false)}
          onSaved={(name) => {
            setCreating(false);
            reload();
            onGrader(name);
          }}
        />
      )}
    </>
  );
}

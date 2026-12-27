'use client';

/** @tier 3 — agents/[slug]-scoped. The Configure modal: the builder's rail +
 * section anatomy applied to editing, on the shared motif components. One
 * dirty state, one save, one re-provision. */

import { useState } from 'react';
import {
  Alert,
  Anchor,
  Badge,
  Callout,
  Button,
  Card,
  CardContent,
  FactList,
  FormField,
  Heading,
  Icon,
  Input,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Separator,
  Stack,
  StatusDot,
  Text,
  Textarea,
  ConfirmDialog,
  Wizard,
  SectionNav,
} from '@keelgate/hades';
import { useBrand } from '@keelgate/theme/brand-provider';
import type { AgentFramework, ModelObject, UpdateAgentTypeRequest } from '@keelgate/shared/api';
import { FrameworkCards } from '../../_components/motif/framework-cards';
import { ACTS_AS } from '../../_components/motif/identity-mode-cards';
import { ModelPicker } from '@keelgate/components';
import { modelsForFramework } from '@keelgate/shared/agent-frameworks';
import { NoModels } from '../../_components/motif/no-models';
import { RunModelChoiceField } from '../../_components/run-model-choice-field';
import { McpToolTree } from '../../_components/motif/mcp-tool-tree';
import { GrantedSummary } from '../../_components/motif/granted-summary';
import { ConnectionCards } from '@keelgate/components';
import { EgressModeCards } from '../../_components/motif/egress-mode-cards';
import { EnvironmentsCard } from '../../_components/motif/environments-card';
import { GuardrailsFields } from '../../_components/motif/guardrail-rows';
import type { GuardrailValues } from '../../_components/motif/guardrail-rows';
import { EffectiveAccessPanel, PermissionHint, permissionHintText } from '@keelgate/components';
import { managedInGit as isManagedInGit, repositoryUrl } from '@keelgate/lib/declarative';
import { useHasScope, useTenantLocked } from '../../../_components/permissions-provider';
import { BUNDLES_WRITE_SCOPE } from '../../../catalogs/_types';
import { nameError } from '../../_types';
import { AgentSkillsSection } from '../../_components/agent-skills-section';
import { RepositoryContentSetting } from '../../_components/repository-content';
import { ModelsFailed } from '../../_components/motif/models-failed';
import { CONFIG_SECTIONS } from './configuration-sections';
import { useAgentConfiguration } from '../_hooks/use-agent-configuration';
import { NewTabLink } from '@keelgate/components/links';
import { APP_ROUTES } from '@keelgate/lib/routing/routes';
import type { ProposalFactory } from '../../../factories/_hooks/use-proposal-factory';
import { ProposeDialog } from '../../../factories/_components/propose-dialog';
import { ProposeNotice } from '../../../factories/_components/propose-notice';
import { UntriedReason } from './untried-version';
import { isFactSection, ReadOnlyConfig } from './read-only-config';

function SectionLabel({ title, desc }: { title: string; desc: string }) {
  return (
    <Stack gap="tight">
      <Text as="span" size="caption" weight="heavy" color="muted">
        {title}
      </Text>
      <Text size="micro" color="subtle">
        {desc}
      </Text>
    </Stack>
  );
}

/** Heads the modal of an agent managed in git: the one place that says every field is read only. */
function ManagedBanner({ repository }: { repository: string | undefined }) {
  const url = repository ? repositoryUrl(repository) : null;
  return (
    <Stack paddingInline="comfortable" paddingBlock="cozy">
      <Callout aria-label="Managed in git">
        <Stack direction="horizontal" align="center" gap="cozy">
          <Icon name="git-branch" size="md" container containerVariant="surface-subtle" label="" />
          <Stack gap="tight">
            <Text as="span" size="supporting" weight="heavy">
              Managed in git
            </Text>
            <Text size="supporting" color="muted">
              This agent&apos;s configuration is managed in git. This is a read-only config view.
              Make changes in{' '}
              {repository ? (
                url ? (
                  <Anchor href={url} target="_blank" rel="noopener noreferrer">
                    {repository}
                  </Anchor>
                ) : (
                  repository
                )
              ) : (
                'the configuration repository'
              )}
              .
            </Text>
          </Stack>
        </Stack>
      </Callout>
    </Stack>
  );
}

/** "a", "a and b", "a, b and c". */
const inWords = (items: string[]) =>
  items.length > 1 ? `${items.slice(0, -1).join(', ')} and ${items.at(-1)}` : (items[0] ?? '');

interface AgentConfigureModalProps {
  open: boolean;
  /** The rail step to open on, e.g. Behaviour from the Instructions card. */
  initialSection?: string | undefined;
  /** The factory from a repository that takes changes of this agent as pull requests. */
  proposeIn?: ProposalFactory | null;
  onClose: () => void;
}

/** Mounts the form only while open, so each open starts from the current agent with no stale edits. */
export function AgentConfigureModal({
  open,
  initialSection,
  proposeIn = null,
  onClose,
}: AgentConfigureModalProps) {
  if (!open) return null;
  return (
    <ConfigureBody
      initialSection={initialSection ?? 'identity'}
      proposeIn={proposeIn}
      onClose={onClose}
    />
  );
}

function ConfigureBody({
  initialSection,
  proposeIn,
  onClose,
}: {
  initialSection: string;
  proposeIn: ProposalFactory | null;
  onClose: () => void;
}) {
  const [proposal, setProposal] = useState<UpdateAgentTypeRequest | null>(null);
  const cfg = useAgentConfiguration(proposeIn ? setProposal : undefined);
  const { productName } = useBrand();
  const [active, setActive] = useState(initialSection);
  const [leaveOpen, setLeaveOpen] = useState(false);
  const locked = useTenantLocked();
  const canCreateBundles = useHasScope(BUNDLES_WRITE_SCOPE);

  if (!cfg.agent) return null;
  const agent = cfg.agent;
  // A declared agent, or any agent in a locked tenant, changes only in the configuration repository.
  const managedInGit = isManagedInGit(agent.declared, locked);
  // Without edit access, or managed in git, every field is read only; the notice above the form says why.
  const readOnly = proposeIn === null && (!agent.canEdit || managedInGit);
  const dirty = !readOnly && cfg.isDirty;
  // An agent managed in git is deleted in its repository, so it has no Danger zone.
  const sections = managedInGit
    ? CONFIG_SECTIONS.filter((x) => x.tone !== 'danger')
    : CONFIG_SECTIONS;
  // What the agent holds can be missing from the catalogues the viewer may read: a model they cannot
  // use, tools or connections they cannot list. A read-only view shows the stored grants regardless.
  const modelOptions: ModelObject[] =
    cfg.modelId && !cfg.models.some((m) => m.id === cfg.modelId)
      ? [
          ...modelsForFramework(cfg.models, cfg.framework, cfg.modelId),
          {
            id: cfg.modelId,
            object: 'model',
            created: 0,
            owned_by: '',
            family: '',
            display_name: cfg.modelId,
            status: 'available',
            aliases: [],
            // The catalogue does not say what this model takes, so the saved level stays on offer.
            ...(cfg.savedReasoningEffort ? { reasoning_efforts: [cfg.savedReasoningEffort] } : {}),
            input_modalities: [],
            output_modalities: [],
            dialects: [],
          },
        ]
      : modelsForFramework(cfg.models, cfg.framework, cfg.modelId);
  const activeSection = sections.find((x) => x.id === active) ?? sections[0]!;
  const descriptions: Record<string, string> = {
    identity:
      'Who this agent is on the control plane. The slug is its permanent identity and cannot change.',
    behaviour: 'How the agent behaves, and the model and framework it runs on.',
    skills: "The bundles this agent's runs start with, and what they take from its repositories.",
    tools:
      'The MCP servers and connections this agent may call. Every call is checked before it runs.',
    network: 'The hosts the agent may reach, and the environments it can run in.',
    guardrails: `Set the ceilings ${productName} enforces at runtime: spend, capacity and loop limits.`,
    danger: 'This cannot be undone.',
  };
  // Escape, the overlay and × all land here: unsaved edits ask before they are lost.
  // A save in flight cannot be taken back, so nothing closes the modal until it lands.
  const handleClose = () => {
    if (cfg.saving) return;
    if (dirty) setLeaveOpen(true);
    else onClose();
  };
  // A refused save keeps the dialog open, with the reason in its footer.
  const saveAndClose = async () => {
    setLeaveOpen(false);
    if (await cfg.handleSave()) onClose();
  };
  const invalid = sections.find((x) => x.id === cfg.saveErrorSection);
  // A new model or framework replaces the agent's instances, and open runs stay on the old ones
  // until they end or the drain period does.
  const rolls = cfg.changes.some((c) => c === 'the model' || c === 'the framework');
  const showFooter = !readOnly && (dirty || cfg.saveSuccess || cfg.saveError !== null);

  const guardrailValues: GuardrailValues = {
    ...cfg.budgets,
    capacity: cfg.maxConcurrentRuns,
    idleTimeoutOn: cfg.idleTimeoutOn,
    idleTimeoutSecs: cfg.idleTimeoutInput,
    ...cfg.loopGuardrails,
  };

  const onGuardrailChange = <K extends keyof GuardrailValues>(
    key: K,
    value: GuardrailValues[K],
  ) => {
    switch (key) {
      case 'agentBudgetOn':
      case 'runBudgetOn':
        cfg.setBudget(key, Boolean(value));
        break;
      case 'agentBudgetUsd':
      case 'runBudgetUsd':
        cfg.setBudget(key, String(value));
        break;
      case 'agentBudgetCadence':
        cfg.setBudget(key, value === 'weekly' ? 'weekly' : 'monthly');
        break;
      case 'capacity':
        cfg.setMaxConcurrentRuns(String(value));
        break;
      case 'idleTimeoutOn':
        cfg.setIdleTimeoutOn(Boolean(value));
        break;
      case 'idleTimeoutSecs':
        cfg.setIdleTimeoutInput(String(value));
        break;
      case 'repeatedCallOn':
      case 'waitRearmOn':
        cfg.setLoopGuardrail(key, Boolean(value));
        break;
      case 'repeatedCallWarn':
      case 'repeatedCallPause':
      case 'waitRearmWarn':
      case 'waitRearmPause':
        cfg.setLoopGuardrail(key, String(value));
        break;
    }
  };

  return (
    <>
      <Modal open onClose={handleClose} size="builder">
        <ModalHeader
          title={`Configure ${agent.name}`}
          titleAccessory={
            readOnly ? (
              <Badge variant="reserved" size="sm" shape="pill">
                <Icon name="lock" size="2xs" label="" />
                Read-only
              </Badge>
            ) : undefined
          }
          borderless={false}
        />
        {proposeIn ? (
          <Stack paddingInline="comfortable" paddingBlock="cozy">
            <ProposeNotice into={proposeIn} />
          </Stack>
        ) : (
          managedInGit && <ManagedBanner repository={agent.repository} />
        )}
        <Stack direction={{ base: 'vertical', lg: 'horizontal' }} grow overflow="hidden" gap="none">
          <SectionNav
            label="Configuration sections"
            sections={sections.map((s) => ({ ...s, invalid: s.id === cfg.saveErrorSection }))}
            current={activeSection.id}
            onSelect={setActive}
          />
          <Wizard.Step>
            <Stack gap="snug">
              <Heading variant="subsection">{activeSection.title}</Heading>
              <Text size="supporting" color="muted">
                {descriptions[activeSection.id]}
              </Text>
            </Stack>
            {!managedInGit && readOnly && (
              <Alert variant="info">
                <Text size="caption">
                  {permissionHintText('change this agent')} Changing it needs the agents:types:
                  {agent.identityMode}:write scope
                  {agent.identityMode === 'autonomous' ? ' and every scope the agent holds.' : '.'}
                </Text>
              </Alert>
            )}
            {readOnly && isFactSection(activeSection.id) && (
              <ReadOnlyConfig section={activeSection.id} agent={agent} cfg={cfg} />
            )}

            {/* ── Identity ─────────────────────────────────────────────────────── */}
            {!readOnly && activeSection.id === 'identity' && (
              <Stack gap="relaxed">
                <FormField label="Display name" required error={nameError(cfg.name)}>
                  <Input
                    hasError={!!nameError(cfg.name)}
                    value={cfg.name}
                    onChange={(e) => cfg.setName(e.target.value)}
                    maxLength={128}
                  />
                </FormField>
                <FormField
                  label="Description"
                  hint="Optional. Shown in the catalogue and on its identity card."
                >
                  <Textarea
                    value={cfg.description}
                    onChange={(e) => cfg.setDescription(e.target.value)}
                    rows={2}
                  />
                </FormField>
                {/* Both are fixed at creation, so they are facts and not fields. */}
                <FactList
                  facts={[
                    { label: 'Slug', value: agent.slug, mono: true, copy: agent.slug },
                    {
                      label: 'Acts as',
                      value: `${ACTS_AS[agent.identityMode]}. Set when the agent was created.`,
                    },
                  ]}
                />
              </Stack>
            )}

            {/* ── Behaviour ────────────────────────────────────────────────────── */}
            {!readOnly && activeSection.id === 'behaviour' && (
              <Stack gap="relaxed">
                <FormField label="System instructions" required>
                  <Textarea
                    value={cfg.systemPrompt}
                    onChange={(e) => cfg.setSystemPrompt(e.target.value)}
                    rows={5}
                    resize="vertical"
                  />
                </FormField>
                <Separator />
                <Stack gap="cozy">
                  <Text as="span" size="caption" weight="heavy" color="muted">
                    Framework
                  </Text>
                  <FrameworkCards
                    value={cfg.framework}
                    onChange={(v: AgentFramework) => cfg.setFramework(v)}
                  />
                </Stack>
                <Stack gap="cozy">
                  <Stack direction="horizontal" align="center">
                    <Text as="span" size="caption" weight="heavy" color="muted">
                      Model
                    </Text>
                    <Stack grow />
                    {!cfg.modelsError && (
                      <Text as="span" size="micro" color="subtle">
                        {modelOptions.length} enabled for this framework
                      </Text>
                    )}
                  </Stack>
                  {cfg.modelsError && (
                    <ModelsFailed
                      message={cfg.modelsError}
                      onRetry={() => void cfg.reloadModels()}
                    />
                  )}
                  {cfg.models.length > 0 && modelOptions.length === 0 && (
                    <NoModels framework={cfg.framework} />
                  )}
                  <ModelPicker
                    models={modelOptions}
                    value={cfg.modelId}
                    onChange={cfg.setModelId}
                    effort={{ value: cfg.reasoningEffort, onChange: cfg.setReasoningEffort }}
                  />
                </Stack>
                <RunModelChoiceField value={cfg.runModelChoice} onChange={cfg.setRunModelChoice} />
              </Stack>
            )}

            {activeSection.id === 'skills' && (
              <Stack gap="relaxed">
                <AgentSkillsSection
                  bundles={cfg.bundleCatalogue.data}
                  error={cfg.bundleCatalogue.error}
                  assigned={cfg.bundles}
                  readOnly={readOnly}
                  canCreate={canCreateBundles}
                  onChange={cfg.setBundles}
                  framework={cfg.framework}
                  tools={{
                    grants: cfg.mcpTools,
                    servers: cfg.mcpLoaded ? cfg.mcpServers.map((s) => s.name) : undefined,
                  }}
                />
                <RepositoryContentSetting
                  value={cfg.repositoryContent}
                  framework={cfg.framework}
                  readOnly={readOnly}
                  onChange={cfg.setRepositoryContent}
                />
              </Stack>
            )}

            {/* ── Tools & access ───────────────────────────────────────────────── */}
            {!readOnly && activeSection.id === 'tools' && (
              <Stack gap="relaxed">
                <GrantedSummary
                  catalog={cfg.mcpCatalog}
                  loaded={cfg.mcpLoaded}
                  granted={cfg.mcpTools}
                  onChange={cfg.setMcpTools}
                />
                {cfg.mcpError && (
                  <Alert variant="error">MCP servers failed to load: {cfg.mcpError}</Alert>
                )}
                <McpToolTree
                  servers={cfg.mcpServers}
                  catalog={cfg.mcpCatalog}
                  granted={cfg.mcpTools}
                  onChange={cfg.setMcpTools}
                />
                <Separator />
                <Stack gap="cozy">
                  <SectionLabel
                    title="Connections"
                    desc="Credentialed connections the agent may call. Credentials are injected just-in-time. The agent never sees them."
                  />
                  {cfg.connectionsError && (
                    <Alert variant="error">
                      Connections failed to load: {cfg.connectionsError}
                    </Alert>
                  )}
                  {cfg.availableConnections && (
                    <ConnectionCards
                      available={cfg.availableConnections}
                      value={cfg.connectors}
                      onChange={cfg.setConnectors}
                    />
                  )}
                </Stack>
              </Stack>
            )}

            {/* ── Network access ───────────────────────────────────────────────── */}
            {!readOnly && activeSection.id === 'network' && (
              <Stack gap="relaxed">
                <Stack gap="cozy">
                  <SectionLabel
                    title="Network egress"
                    desc="The hosts the agent may reach directly."
                  />
                  <EgressModeCards
                    mode={cfg.connectivityMode}
                    hosts={cfg.connectivityHosts}
                    onModeChange={cfg.setConnectivityMode}
                    onHostsChange={cfg.setConnectivityHosts}
                  />
                </Stack>
                <Stack gap="cozy">
                  <SectionLabel
                    title="Environments"
                    desc="The sandboxes this agent can run in. Their egress hosts and connections join the agent's effective access."
                  />
                  <EnvironmentsCard
                    environments={cfg.environmentCatalogue.data}
                    value={cfg.environments}
                    onChange={cfg.setEnvironments}
                    loading={cfg.environmentCatalogue.status === 'loading'}
                    error={cfg.environmentCatalogue.error}
                  />
                </Stack>
                <EffectiveAccessPanel
                  access={cfg.effectiveAccess}
                  loading={!cfg.effectiveAccess && !cfg.accessError}
                  error={cfg.accessError}
                />
              </Stack>
            )}

            {/* ── Guardrails ───────────────────────────────────────────────────── */}
            {!readOnly && activeSection.id === 'guardrails' && (
              <Stack gap="relaxed">
                <GuardrailsFields values={guardrailValues} onChange={onGuardrailChange} />
              </Stack>
            )}

            {/* ── Danger zone ──────────────────────────────────────────────────── */}
            {activeSection.id === 'danger' && (
              <Stack gap="relaxed">
                <Card>
                  <CardContent padded>
                    <Stack
                      direction={{ base: 'vertical', sm: 'horizontal' }}
                      justify="between"
                      gap="cozy"
                    >
                      <Stack gap="tight">
                        <Text size="supporting" weight="emphasis">
                          Delete this agent
                        </Text>
                        <Text size="supporting" color="muted">
                          Deregisters the agent, tears down its workload, and terminates all
                          associated runs.
                        </Text>
                      </Stack>
                      <Stack shrink={false} align="start">
                        <PermissionHint allowed={agent.canDelete} action="delete this agent">
                          <Button
                            variant="destructive"
                            size="sm"
                            disabled={!agent.canDelete}
                            onClick={() => cfg.setDeleteOpen(true)}
                          >
                            Delete agent
                          </Button>
                        </PermissionHint>
                      </Stack>
                    </Stack>
                  </CardContent>
                </Card>
              </Stack>
            )}
          </Wizard.Step>
        </Stack>
        {showFooter && (
          <>
            <Separator />
            <ModalFooter>
              {/* On a phone the words take their own lines, so the buttons stay on screen. */}
              <Stack
                direction={{ base: 'vertical', sm: 'horizontal' }}
                justify="between"
                gap="snug"
                grow
              >
                <Stack
                  direction="horizontal"
                  align="center"
                  gap="snug"
                  wrap
                  minWidth="none"
                  grow={cfg.untried !== null}
                >
                  {cfg.untried !== null ? (
                    <Stack gap="snug" grow minWidth="none">
                      <UntriedReason
                        verdict={cfg.untried}
                        value={cfg.untriedReason}
                        onChange={cfg.setUntriedReason}
                      />
                      {/* Beside this page, so that what was typed here stays. */}
                      <Text size="caption" color="muted">
                        Or{' '}
                        <Anchor asChild size="inherit">
                          <NewTabLink href={`${APP_ROUTES.agents.detail(agent.slug)}?tab=evals`}>
                            compare it under Evals
                          </NewTabLink>
                        </Anchor>{' '}
                        first. It opens in a new tab.
                      </Text>
                    </Stack>
                  ) : cfg.saveError !== null ? (
                    <>
                      <Stack role="alert" minWidth="none">
                        <Text size="caption" color="status-error">
                          {cfg.saveError}
                        </Text>
                      </Stack>
                      {invalid && invalid.id !== activeSection.id && (
                        <Button variant="ghost" size="sm" onClick={() => setActive(invalid.id)}>
                          Go to {invalid.title}
                        </Button>
                      )}
                    </>
                  ) : cfg.saveSuccess && !dirty ? (
                    <>
                      <StatusDot size="sm" status="healthy" />
                      <Text as="span" size="caption">
                        Changes saved
                      </Text>
                    </>
                  ) : (
                    <Stack gap="tight">
                      <Text as="span" size="caption" color="muted" tabular>
                        {cfg.changes.length} unsaved{' '}
                        {cfg.changes.length === 1 ? 'change' : 'changes'}
                      </Text>
                      {rolls && (
                        <Text size="caption" color="muted">
                          New runs use the new model and framework. Runs in progress keep the old
                          ones; very long ones can be stopped.
                        </Text>
                      )}
                      {/* An effort goes with each new run and replaces no instance. */}
                      {!rolls && cfg.changes.includes('the effort') && (
                        <Text size="caption" color="muted">
                          New runs use the new effort.
                        </Text>
                      )}
                      {cfg.removesAccess && (
                        <Text size="caption" color="muted">
                          Access you removed ends at once, also for runs in progress.
                        </Text>
                      )}
                    </Stack>
                  )}
                </Stack>
                <Stack
                  direction="horizontal"
                  align="center"
                  justify="end"
                  gap="snug"
                  shrink={false}
                >
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={cfg.handleDiscard}
                    disabled={!dirty || cfg.saving}
                  >
                    Discard
                  </Button>
                  <Button
                    size="sm"
                    onClick={() => void cfg.handleSave()}
                    disabled={
                      !dirty || cfg.saving || (cfg.untried !== null && !cfg.untriedReason.trim())
                    }
                  >
                    {cfg.saving
                      ? 'Saving…'
                      : cfg.untried !== null
                        ? 'Save all the same'
                        : proposeIn
                          ? 'Propose change'
                          : 'Save changes'}
                  </Button>
                </Stack>
              </Stack>
            </ModalFooter>
          </>
        )}
      </Modal>

      <Modal open={leaveOpen} onClose={() => setLeaveOpen(false)} size="sm">
        <ModalHeader title={proposeIn ? 'Propose your changes?' : 'Save your changes?'} />
        <ModalBody flushY>
          <Text size="supporting" color="muted">
            You changed {inWords(cfg.changes)}.
          </Text>
        </ModalBody>
        <ModalFooter>
          <Button variant="ghost" size="sm" onClick={() => setLeaveOpen(false)}>
            Keep editing
          </Button>
          <Button variant="outline" size="sm" onClick={onClose}>
            Discard
          </Button>
          <Button size="sm" onClick={() => void saveAndClose()}>
            {proposeIn ? 'Propose change' : 'Save changes'}
          </Button>
        </ModalFooter>
      </Modal>

      {proposal && proposeIn && (
        <ProposeDialog
          into={proposeIn}
          kind="agents"
          itemId={agent.id}
          name={agent.name}
          change={proposal}
          onCancel={() => setProposal(null)}
          onDone={onClose}
        />
      )}

      <ConfirmDialog
        open={cfg.deleteOpen}
        onClose={() => cfg.setDeleteOpen(false)}
        title="Delete agent"
        description={`Permanently delete "${agent.name}"? All associated runs will be terminated. This cannot be undone.`}
        confirmLabel="Delete agent"
        onConfirm={() => void cfg.handleDelete()}
        confirming={cfg.deleting}
        error={cfg.deleteError}
      />
    </>
  );
}

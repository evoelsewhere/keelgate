'use client';

/** @tier 3 — agents-scoped. The builder's Skills step after Behaviour: the bundles the agent's runs start with.
 * Choosing no bundle is valid. */

import { SectionHeading, Stack } from '@keelgate/hades';
import { useHasScope } from '../../../_components/permissions-provider';
import { useAgentBuilderContext } from '../../_context/agent-builder-context';
import { BUNDLES_WRITE_SCOPE } from '../../../catalogs/_types';
import { AgentSkillsSection } from '../agent-skills-section';
import { RepositoryContentSetting } from '../repository-content';

export function StepSkills() {
  const { fields, setField, catalogues } = useAgentBuilderContext();
  const canCreate = useHasScope(BUNDLES_WRITE_SCOPE);
  const loading = catalogues.status.bundles === 'loading';

  return (
    <Stack gap="relaxed">
      <SectionHeading
        title="Skills and plugins"
        description="The bundles this agent's runs start with, and what they take from its repositories."
      />
      <AgentSkillsSection
        bundles={loading ? null : catalogues.bundles}
        error={catalogues.errors.bundles}
        assigned={fields.bundles}
        readOnly={false}
        canCreate={canCreate}
        onChange={(next) => setField('bundles', next)}
        framework={fields.framework}
        tools={{
          grants: fields.mcpTools,
          servers:
            catalogues.status.mcp === 'success'
              ? catalogues.mcpServers.map((s) => s.name)
              : undefined,
        }}
      />
      <RepositoryContentSetting
        value={fields.repositoryContent}
        framework={fields.framework}
        onChange={(next) => setField('repositoryContent', next)}
      />
    </Stack>
  );
}

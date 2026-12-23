/**
 * @tier 2 — keelgate-domain-aware: maps a principal type to its icon and label. Every type is the
 * same neutral chip: a type is not a status, so it takes no colour (DESIGN.md). The wire values read Agent, Person, API key and, for
 * `SERVICE`, "Trigger" (triggers are the service identities users see); an unknown type shows as it is. Used by: policy (grants, grant detail, evaluate), model-gateway
 * budgets.
 */
import { Badge, Icon, type IconName } from '@keelgate/hades';

export type PrincipalType = 'AGENT' | 'HUMAN' | 'PAT' | 'SERVICE';

const PRINCIPAL_LABELS: Record<string, string> = {
  AGENT: 'Agent',
  HUMAN: 'Person',
  PAT: 'API key',
  SERVICE: 'Trigger',
};

const PRINCIPAL_ICONS: Record<string, IconName> = {
  AGENT: 'bot',
  HUMAN: 'user',
  PAT: 'key',
  SERVICE: 'zap',
};

/** What a principal type is called in the UI. The wire value is unchanged. */
export function principalLabel(type: PrincipalType | (string & {})): string {
  return Object.hasOwn(PRINCIPAL_LABELS, type) ? PRINCIPAL_LABELS[type]! : type;
}

export interface PrincipalBadgeProps {
  /** A principal type. One that is not known shows as it is, with no icon. */
  type: PrincipalType | (string & {});
}

export function PrincipalBadge({ type }: PrincipalBadgeProps) {
  const icon = Object.hasOwn(PRINCIPAL_ICONS, type) ? PRINCIPAL_ICONS[type] : undefined;
  return (
    <Badge variant="elevated" size="sm">
      {icon && <Icon name={icon} size="xs" color="muted" />}
      {principalLabel(type)}
    </Badge>
  );
}

'use client';

/** @tier 3: factories-scoped. What an import would do with each item, and the choices it leaves. */

import { useId, useState } from 'react';
import Link from 'next/link';
import {
  Alert,
  Badge,
  Button,
  Checkbox,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Icon,
  List,
  ListItem,
  ModalColumns,
  Stack,
  Text,
} from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { PlannedImportItem, RepositoryImportPreview } from '@keelgate/shared/api';
import {
  ACTION_WORDS,
  IMPORT_KINDS,
  itemKey,
  itemName,
  kindCounts,
  shortCommit,
} from '../../_lib/repository-import';

export interface ImportOptions {
  follow: boolean;
  takeOver: boolean;
  startTriggers: boolean;
}

export const FIRST_OPTIONS: ImportOptions = { follow: true, takeOver: false, startTriggers: false };

/** Also what the dialog asks for while nobody agreed to it. */
export const replaceLabel = (n: number) =>
  `Replace the ${n === 1 ? 'item that exists' : `${n} items that exist`} already`;

const ACTION_BADGE = {
  create: 'secondary',
  update: 'secondary',
  unchanged: 'dim',
  take_over: 'degraded',
  conflict: 'error',
  delete: 'error',
} as const satisfies Record<PlannedImportItem['action'], string>;

export interface ImportPlanProps {
  preview: RepositoryImportPreview;
  /** Empty for the default branch. */
  branch: string;
  options: ImportOptions;
  onChange: (options: ImportOptions) => void;
  disabled: boolean;
}

export function ImportPlan({ preview, branch, options, onChange, disabled }: ImportPlanProps) {
  const { items } = preview;
  const doing = (action: PlannedImportItem['action']) => items.filter((i) => i.action === action);
  const existing = doing('take_over');
  const taken = doing('conflict');
  const newTriggers = doing('create').filter((i) => i.kind === 'triggers');
  const known = preview.import_id !== undefined;
  const waiting = items.filter((i) => i.problem);
  const groups = (
    <Stack gap="tight">
      {IMPORT_KINDS.map((kind) => {
        const group = items.filter((i) => i.kind === kind);
        return group.length > 0 && <Group key={kind} items={group} open={items.length <= FEW} />;
      })}
    </Stack>
  );

  return (
    <Stack gap="comfortable">
      <Stack gap="tight">
        <Text weight="heavy">{preview.name}</Text>
        <Text size="caption" color="muted">
          {kindCounts(items)} in {preview.repository}, commit {shortCommit(preview.commit)}
        </Text>
      </Stack>

      {known && (
        <Alert variant="info">
          <Text size="supporting">
            This repository is a factory already.{' '}
            <Link href={APP_ROUTES.factories.detail(preview.import_id!)}>Open it</Link> to sync it.
          </Text>
        </Alert>
      )}
      {waiting.length > 0 && (
        <Alert variant="warning">
          <Stack gap="tight">
            {waiting.map((item) => (
              <Text key={`${item.kind}/${item.name}`} size="supporting">
                {itemName(item)} {item.problem}.
              </Text>
            ))}
            <Text size="caption" color="muted">
              Add what is missing, or change the name in the repository. The import applies{' '}
              {waiting.length === 1 ? 'this item' : 'these items'} once it is there.
            </Text>
          </Stack>
        </Alert>
      )}
      {taken.length > 0 && (
        <Alert variant="warning">
          Another repository or a configuration file manages {taken.map(itemName).join(', ')}. The
          import leaves {taken.length === 1 ? 'it' : 'them'} alone.
        </Alert>
      )}

      {known ? (
        groups
      ) : (
        <ModalColumns>
          <Stack gap="cozy">
            {existing.length > 0 && (
              <Option
                label={replaceLabel(existing.length)}
                hint="History and runs stay, and so does a spending limit the repository does not name. The other settings become those of the repository, and from then on change there."
                checked={options.takeOver}
                onChange={(takeOver) => onChange({ ...options, takeOver })}
                disabled={disabled}
              />
            )}
            <Option
              label="Sync automatically"
              hint={`Each change on ${branch || 'the default branch'} is applied within about a minute, also when it removes something. Whoever can merge into it can change these agents and what they may do, up to your own rights today.`}
              checked={options.follow}
              onChange={(follow) => onChange({ ...options, follow })}
              disabled={disabled}
            />
            {newTriggers.length > 0 && (
              <Option
                label="Turn the new triggers on"
                hint="Left off, no run starts until you turn them on, which the factory's page offers. A sync never turns one on, and the repository can turn one off."
                checked={options.startTriggers}
                onChange={(startTriggers) => onChange({ ...options, startTriggers })}
                disabled={disabled}
              />
            )}
          </Stack>
          {groups}
        </ModalColumns>
      )}
    </Stack>
  );
}

/** As many items show at once. More are folded by kind, so that the choices stay in sight. */
const FEW = 6;

/** The items of one kind behind a line that says how many there are and what happens to them. */
function Group({ items, open: first }: { items: PlannedImportItem[]; open: boolean }) {
  const [open, setOpen] = useState(first);
  const actions = [...new Set(items.map((i) => i.action))];
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <CollapsibleTrigger asChild>
        <Button type="button" variant="ghost" size="sm" fullWidth>
          <Stack direction="horizontal" align="center" gap="snug" grow minWidth="none">
            <Icon
              name={open ? 'chevron-down' : 'chevron-right'}
              size="2xs"
              color="subtle"
              label=""
            />
            <Text as="span" size="supporting" weight="emphasis">
              {kindCounts(items)}
            </Text>
            <Stack grow />
            {actions.map((action) => {
              const n = items.filter((i) => i.action === action).length;
              return (
                <Badge key={action} variant={ACTION_BADGE[action]} size="sm">
                  {actions.length > 1 ? `${ACTION_WORDS[action]} ${n}` : ACTION_WORDS[action]}
                </Badge>
              );
            })}
          </Stack>
        </Button>
      </CollapsibleTrigger>
      <CollapsibleContent>
        <Stack paddingInline="cozy">
          <List separator>
            {items.map((item) => (
              <ListItem key={itemKey(item)}>
                <Stack
                  direction="horizontal"
                  align="center"
                  justify="between"
                  gap="cozy"
                  paddingBlock="snug"
                >
                  <Stack gap="tight" minWidth="none">
                    <Text as="span" size="supporting">
                      {item.label}
                    </Text>
                    <Text as="span" size="caption" color="muted">
                      {[item.name !== item.label && item.name, item.detail]
                        .filter(Boolean)
                        .join(', ')}
                    </Text>
                  </Stack>
                  {/* Where all of them share it, the line above says it. */}
                  {actions.length > 1 && (
                    <Badge variant={ACTION_BADGE[item.action]} size="sm">
                      {ACTION_WORDS[item.action]}
                    </Badge>
                  )}
                </Stack>
              </ListItem>
            ))}
          </List>
        </Stack>
      </CollapsibleContent>
    </Collapsible>
  );
}

function Option({
  label,
  hint,
  checked,
  onChange,
  disabled,
}: {
  label: string;
  hint: string;
  checked: boolean;
  onChange: (on: boolean) => void;
  disabled: boolean;
}) {
  const id = useId();
  return (
    <Stack gap="tight">
      <Checkbox id={id} checked={checked} onChange={onChange} disabled={disabled}>
        <Text as="span" size="supporting">
          {label}
        </Text>
      </Checkbox>
      <Text size="caption" color="muted">
        {hint}
      </Text>
    </Stack>
  );
}

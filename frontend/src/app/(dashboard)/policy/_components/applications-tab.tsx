'use client';

/**
 * @tier 3 — policy-scoped. The applications (OAuth clients) that may sign people in, on the Policy
 * page's Applications tab.
 */

import { useState } from 'react';
import { useRouter } from 'next/navigation';
import {
  Button,
  EmptyState,
  FactList,
  Icon,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Stack,
  Text,
} from '@keelgate/hades';
import {
  DeleteItemDialog,
  ItemStateWords,
  RecordCard,
  RecordList,
  useIsDesktop,
  useRefreshWhileConnecting,
} from '@keelgate/components';
import { isEditableItem, type OAuthClientItem } from '@keelgate/shared/console-items';
import { useHasScope, useTenantLocked } from '../../_components/permissions-provider';
import { ApplicationFormDialog } from './application-form-dialog';
import { DidNotLoad } from './did-not-load';

export interface ApplicationsData {
  applications: OAuthClientItem[];
  /** False when the tenant takes its changes from files. */
  apiAuthoring: boolean;
  error: string | null;
}

type Change = 'facts' | 'edit' | 'delete';

export function ApplicationsTab({ applications, apiAuthoring, error }: ApplicationsData) {
  const router = useRouter();
  const size = useIsDesktop() ? 'sm' : 'lg';
  const holdsWrite = useHasScope('platform:oauth-clients:write');
  const locked = useTenantLocked();
  const canChange = holdsWrite && apiAuthoring && !locked;
  const [adding, setAdding] = useState(false);
  const [open, setOpen] = useState<{ name: string; view: Change } | null>(null);
  useRefreshWhileConnecting(applications.some((a) => a.state === 'connecting'));

  if (error) {
    return <DidNotLoad title="Applications did not load" description={error} />;
  }

  const addButton = canChange && (
    <Button variant="outline" onClick={() => setAdding(true)}>
      <Icon name="plus" size="2xs" />
      Add application
    </Button>
  );
  const chosen = applications.find((a) => a.name === open?.name);
  const editable = canChange && isEditableItem(chosen);
  const close = () => setOpen(null);
  const saved = () => {
    close();
    setAdding(false);
    router.refresh();
  };

  return (
    <Stack gap="comfortable">
      <Text size="supporting" color="muted">
        Applications that sign people in and act for them, with the access each person has.
      </Text>
      {applications.length === 0 ? (
        <EmptyState
          icon="key"
          title="No applications yet"
          description={
            canChange
              ? 'Add one here, or declare it in the configuration.'
              : 'An admin declares applications in the configuration.'
          }
          {...(addButton && { action: addButton })}
        />
      ) : (
        <RecordList
          data={applications}
          getRowKey={(a) => `${a.managed_by}:${a.name}`}
          sortBy={(a) => a.client_name || a.client_id}
          noun="applications"
          {...(addButton && { toolbar: <Stack direction="horizontal">{addButton}</Stack> })}
          renderItem={(a) => (
            <RecordCard
              title={a.client_name || a.client_id}
              subtitle={
                <Text size="caption" color="muted" mono truncate>
                  {a.client_id}
                </Text>
              }
              trailing={<ItemStateWords item={a} />}
              footer={
                <Text size="caption" color="subtle" truncate title={a.redirect_uris.join('\n')}>
                  {a.redirect_uris[0]}
                  {a.redirect_uris.length > 1 && ` and ${a.redirect_uris.length - 1} more`}
                </Text>
              }
              label={`View details for ${a.client_name || a.client_id}`}
              onClick={() => setOpen({ name: a.name, view: 'facts' })}
            />
          )}
        />
      )}

      {chosen && open?.view === 'facts' && (
        <Modal open onClose={close} size="lg">
          <ModalHeader title={chosen.client_name || chosen.client_id} description="Application" />
          <ModalBody flushY>
            <FactList
              stacked
              facts={[
                { label: 'Client id', value: chosen.client_id, mono: true, copy: chosen.client_id },
                {
                  label: 'Redirect addresses',
                  value: (
                    <Stack gap="none" minWidth="none">
                      {chosen.redirect_uris.map((uri) => (
                        <Text key={uri} size="supporting" mono style={{ overflowWrap: 'anywhere' }}>
                          {uri}
                        </Text>
                      ))}
                    </Stack>
                  ),
                },
                {
                  label: 'Managed',
                  value: chosen.managed_by === 'file' ? 'Managed in files' : 'In the console',
                },
              ]}
            />
          </ModalBody>
          <ModalFooter>
            {editable ? (
              <>
                <Button
                  variant="ghost"
                  size={size}
                  onClick={() => setOpen({ name: chosen.name, view: 'delete' })}
                >
                  Delete
                </Button>
                <Button
                  variant="outline"
                  size={size}
                  onClick={() => setOpen({ name: chosen.name, view: 'edit' })}
                >
                  Edit
                </Button>
              </>
            ) : (
              <Button variant="ghost" size={size} onClick={close}>
                Close
              </Button>
            )}
          </ModalFooter>
        </Modal>
      )}
      {adding && <ApplicationFormDialog onClose={() => setAdding(false)} onSaved={saved} />}
      {editable && open?.view === 'edit' && (
        <ApplicationFormDialog application={chosen} onClose={close} onSaved={saved} />
      )}
      {editable && open?.view === 'delete' && (
        <DeleteItemDialog
          kind="oauth-clients"
          name={chosen.name}
          title={`Delete ${chosen.client_name || chosen.client_id}`}
          description="Nobody can sign in through it again. People signed in through it stay signed in until their token expires."
          onClose={close}
          onDeleted={saved}
        />
      )}
    </Stack>
  );
}

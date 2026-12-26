'use client';

/** @tier 3 · memory-scoped. The settings of the nightly tidying: on or off, model, hour and limit. */

import { useEffect, useId, useState } from 'react';
import {
  Alert,
  Button,
  Form,
  FormField,
  Input,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  NativeSelect,
  ToggleRow,
} from '@keelgate/hades';
import { useIsDesktop, useNow, useTimeZone } from '@keelgate/components';
import type { DreamSettings, ModelObject } from '@keelgate/shared/api';
import { fetchModels } from '../../agents/_services/agents-api';
import { hourOptions } from '../_lib/dream-hours';
import { memoryFailure, setDreams } from '../_services/memories-api';

const MAX_LIMIT = 50;

export function DreamSettingsForm({
  settings,
  onClose,
  onSaved,
}: {
  settings: DreamSettings;
  onClose: () => void;
  onSaved: () => void;
}) {
  const size = useIsDesktop() ? 'sm' : 'lg';
  const formId = useId();
  const timeZone = useTimeZone();
  const now = useNow();
  const [enabled, setEnabled] = useState(settings.enabled);
  const [model, setModel] = useState(settings.model);
  const [hour, setHour] = useState(settings.hour);
  const [limit, setLimit] = useState(String(settings.limit_usd));
  const [models, setModels] = useState<ModelObject[] | null>(null);
  const [modelsError, setModelsError] = useState<string | null>(null);
  const [problems, setProblems] = useState<{ model?: string; limit?: string }>({});
  const [failure, setFailure] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let current = true;
    void fetchModels().then(({ data, error }) => {
      if (!current) return;
      setModels(data);
      setModelsError(error);
    });
    return () => {
      current = false;
    };
  }, []);

  async function save() {
    if (busy) return;
    const usd = Number(limit);
    const found = {
      ...(enabled && !model && { model: 'Choose a model.' }),
      ...(!(usd > 0 && usd <= MAX_LIMIT) && { limit: `Write an amount up to ${MAX_LIMIT}.` }),
    };
    setProblems(found);
    setFailure(null);
    if (Object.keys(found).length) return;
    setBusy(true);
    const res = await setDreams({ enabled, model, hour, limit_usd: usd });
    setBusy(false);
    if (!res.ok) return setFailure(memoryFailure(res));
    onSaved();
  }

  const kept = model && !models?.some((m) => m.id === model);
  const modelProblem = problems.model ?? modelsError;
  return (
    <Modal open onClose={busy ? () => undefined : onClose} size="lg" dismissOnOutsideClick={false}>
      <ModalHeader
        title="Nightly tidying"
        description="It only proposes. A person accepts each change."
      />
      <ModalBody>
        <Form
          id={formId}
          aria-label="Nightly tidying"
          gap="comfortable"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            void save();
          }}
        >
          <ToggleRow
            label="Tidy memories at night"
            description="The model reads the memories of every agent and repository, what runs said about them, and errors that runs keep ending with."
            checked={enabled}
            onChange={setEnabled}
          />
          <FormField label="Model" {...(modelProblem && { error: modelProblem })}>
            <NativeSelect value={model} onChange={(e) => setModel(e.target.value)}>
              <option value="">{models ? 'Choose a model' : 'Loading models…'}</option>
              {kept && <option value={model}>{model}</option>}
              {(models ?? []).map((m) => (
                <option key={m.id} value={m.id}>
                  {m.display_name || m.id}
                </option>
              ))}
            </NativeSelect>
          </FormField>
          <FormField
            label="From"
            hint={`In your time zone, ${timeZone}. It moves by an hour when your clocks change. A night begins once no run waits, within six hours.`}
          >
            <NativeSelect value={hour} onChange={(e) => setHour(Number(e.target.value))}>
              {hourOptions(timeZone, now).map((o) => (
                <option key={o.hour} value={o.hour}>
                  {o.label}
                </option>
              ))}
            </NativeSelect>
          </FormField>
          <FormField
            label="Limit per night in USD"
            hint="A night ends once it cost this much."
            {...(problems.limit && { error: problems.limit })}
          >
            <Input inputMode="decimal" value={limit} onChange={(e) => setLimit(e.target.value)} />
          </FormField>
          {failure && <Alert variant="error">{failure}</Alert>}
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size={size} onClick={onClose} disabled={busy}>
          Cancel
        </Button>
        <Button type="submit" form={formId} size={size} disabled={busy}>
          {busy ? 'Saving…' : 'Save'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

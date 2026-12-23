'use client';

/** @tier 3 — environments-scoped. The wizard's Setup step: the script and the plain variables. */

import { Button, Icon, Input, SectionLabel, Stack, Text, Textarea } from '@keelgate/hades';
import type { EnvironmentVariable } from '@keelgate/shared/api';

export interface SetupStepProps {
  script: string;
  onScriptChange: (next: string) => void;
  variables: EnvironmentVariable[];
  onVariablesChange: (next: EnvironmentVariable[]) => void;
  /** The API's refusal of one variable, shown at its row. */
  refusal: { name: string; message: string } | null;
}

export function SetupStep({
  script,
  onScriptChange,
  variables,
  onVariablesChange,
  refusal,
}: SetupStepProps) {
  const set = (index: number, next: Partial<EnvironmentVariable>) =>
    onVariablesChange(variables.map((v, i) => (i === index ? { ...v, ...next } : v)));

  return (
    <Stack gap="relaxed">
      <Stack gap="snug">
        <SectionLabel>Setup script</SectionLabel>
        <Text size="supporting" color="muted" id="setup-script-help">
          Runs once, before the agent&apos;s first command, with the software and access of this
          environment. It has 10 minutes. Its home folder is kept for this agent and the next run
          starts from it. A script that fails does not stop the run.
        </Text>
        <Textarea
          mono
          resize="vertical"
          rows={9}
          spellCheck={false}
          autoCapitalize="off"
          aria-label="Setup script"
          aria-describedby="setup-script-help"
          value={script}
          onChange={(e) => onScriptChange(e.target.value)}
          placeholder={'git clone https://github.com/example/app\ncd app && npm ci'}
        />
      </Stack>

      <Stack gap="snug">
        <SectionLabel>Variables</SectionLabel>
        <Text size="supporting" color="muted">
          Plain settings of the sandbox, such as a log level. Not for secrets: anyone who reads this
          environment sees them. Add a key or a password as a connection.
        </Text>
        {variables.map((variable, i) => {
          const error = refusal && refusal.name === variable.name ? refusal.message : null;
          const errorId = `variable-${i}-error`;
          return (
            <Stack key={i} gap="tight">
              <Stack direction="horizontal" align="center" gap="snug">
                {/* On a phone the value goes under the name, so both can be read. */}
                <Stack direction="horizontal" wrap gap="snug" grow minWidth="none">
                  <Stack style={{ flex: '2 1 12rem', minWidth: 0 }}>
                    <Input
                      mono
                      aria-label={`Variable ${i + 1} name`}
                      placeholder="NAME"
                      value={variable.name}
                      spellCheck={false}
                      onChange={(e) => set(i, { name: e.target.value })}
                      hasError={error !== null}
                      {...(error && { 'aria-describedby': errorId })}
                    />
                  </Stack>
                  <Stack style={{ flex: '3 1 12rem', minWidth: 0 }}>
                    <Input
                      mono
                      aria-label={`Variable ${i + 1} value`}
                      placeholder="value"
                      value={variable.value}
                      spellCheck={false}
                      onChange={(e) => set(i, { value: e.target.value })}
                    />
                  </Stack>
                </Stack>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  aria-label={`Remove variable ${variable.name || i + 1}`}
                  onClick={() => onVariablesChange(variables.filter((_, n) => n !== i))}
                >
                  <Icon name="close" size="2xs" />
                </Button>
              </Stack>
              {error && (
                <Text size="caption" color="muted" id={errorId} role="alert">
                  {error}
                </Text>
              )}
            </Stack>
          );
        })}
        <Stack direction="horizontal">
          <Button
            variant="ghost"
            size="sm"
            onClick={() => onVariablesChange([...variables, { name: '', value: '' }])}
          >
            <Icon name="plus" size="xs" />
            Add variable
          </Button>
        </Stack>
      </Stack>
    </Stack>
  );
}

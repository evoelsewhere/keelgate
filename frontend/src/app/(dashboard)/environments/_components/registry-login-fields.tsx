'use client';

/** @tier 3 — environments-scoped. The user name and password of an image's registry. */

import { FormField, Input, Stack } from '@keelgate/hades';

export function RegistryLoginFields({
  username,
  password,
  onUsername,
  onPassword,
  error,
}: {
  username: string;
  password: string;
  onUsername: (value: string) => void;
  onPassword: (value: string) => void;
  /** The server's refusal of the pair. */
  error?: string;
}) {
  return (
    <Stack gap="cozy">
      <FormField label="User name">
        <Input autoComplete="off" value={username} onChange={(e) => onUsername(e.target.value)} />
      </FormField>
      <FormField
        label="Password or access token"
        hint="It is stored encrypted and never shown again."
        {...(error && { error })}
      >
        <Input
          type="password"
          autoComplete="new-password"
          value={password}
          onChange={(e) => onPassword(e.target.value)}
        />
      </FormField>
    </Stack>
  );
}

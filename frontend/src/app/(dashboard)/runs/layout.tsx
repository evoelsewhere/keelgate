/** Runs is the console's home page, so the open steps of a new install sit above it. */
import { Stack } from '@keelgate/hades';

import { SetupSteps } from './_components/setup-steps';

export default function RunsLayout({ children }: { children: React.ReactNode }) {
  return (
    <Stack gap="comfortable" minWidth="none">
      <SetupSteps />
      {children}
    </Stack>
  );
}

import type { ReactNode } from 'react';
import type { Meta, StoryObj } from '@storybook/react';
import { KeelgateMark } from '@keelgate/components';
import { BrandLogo, Stack, Text } from '@keelgate/hades';
import { defaultTheme } from '@keelgate/theme/default';

const meta: Meta = {
  title: 'Keelgate/Brand',
  parameters: { layout: 'fullscreen' },
};

export default meta;

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Stack gap="comfortable">
      <Text size="supporting" color="muted">
        {title}
      </Text>
      {children}
    </Stack>
  );
}

export const Identity: StoryObj = {
  render: () => (
    <Stack gap="relaxed" style={{ padding: 48, maxWidth: 1100 }}>
      <Section title="Mark and wordmark">
        <BrandLogo
          dark={defaultTheme.logo.dark}
          light={defaultTheme.logo.light}
          size={150}
          title={defaultTheme.productName}
        />
      </Section>

      <Section title="App icon, as in the browser tab and the folded sidebar">
        <Stack direction="horizontal" gap="relaxed" align="center">
          <BrandLogo dark="/icon.svg" light="/icon.svg" size={48} />
          <BrandLogo dark="/icon.svg" light="/icon.svg" size={28} />
          <BrandLogo dark="/icon.svg" light="/icon.svg" size={16} />
        </Stack>
      </Section>

      <Section title="Sizes and single-colour versions">
        <Stack direction="horizontal" gap="relaxed" align="center">
          <KeelgateMark size={48} />
          <KeelgateMark size={32} />
          <KeelgateMark size={16} />
          <KeelgateMark size={48} tone="mono" />
          <KeelgateMark size={16} tone="mono" />
        </Stack>
      </Section>
    </Stack>
  ),
};

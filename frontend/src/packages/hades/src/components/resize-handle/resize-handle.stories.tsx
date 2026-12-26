import { useState } from 'react';
import type { Meta, StoryObj } from '@storybook/react';
import { Example } from '../../docs/story-ui';
import { Text } from '../typography/typography';
import { ResizeHandle } from './resize-handle';

/**
 * ResizeHandle
 *
 * The edge between two panes that a person drags to change the width of one. Its parent is
 * positioned and holds the pane.
 */
const meta: Meta<typeof ResizeHandle> = {
  title: 'Hades/Atoms/ResizeHandle',
  component: ResizeHandle,
  tags: ['autodocs'],
  parameters: { layout: 'padded' },
};

export default meta;
type Story = StoryObj<typeof ResizeHandle>;

function Panes({ pane }: { pane: 'start' | 'end' }) {
  const [width, setWidth] = useState(200);
  const resizable = (
    <div className="relative shrink-0 bg-surface p-4" style={{ width }}>
      <Text size="supporting">{width} px</Text>
      <ResizeHandle
        label="Pane width"
        pane={pane}
        value={width}
        min={120}
        max={320}
        defaultValue={200}
        onChange={setWidth}
      />
    </div>
  );
  const rest = (
    <div className="flex-1 p-4">
      <Text size="supporting" color="muted">
        Drag the edge, or focus it and use the arrow keys. A double click brings 200 px back.
      </Text>
    </div>
  );
  return (
    <div className="flex h-40 overflow-hidden rounded-md bg-canvas">
      {pane === 'start' ? resizable : rest}
      {pane === 'start' ? rest : resizable}
    </div>
  );
}

export const Overview: Story = {
  render: () => (
    <div className="space-y-8">
      <Example title="A pane before the edge">
        <Panes pane="start" />
      </Example>
      <Example title="A pane after the edge">
        <Panes pane="end" />
      </Example>
    </div>
  ),
};

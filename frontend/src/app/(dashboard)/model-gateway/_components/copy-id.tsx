/** @tier 3 — model-gateway-scoped. The copy button of a model id in a row that opens on press. */
import { CopyButton, Stack } from '@keelgate/hades';

export function CopyId({ id }: { id: string }) {
  return (
    // The press is the button's own: the row under it must not open.
    <Stack shrink onClick={(e) => e.stopPropagation()}>
      <CopyButton value={id} label={`Copy ${id}`} />
    </Stack>
  );
}

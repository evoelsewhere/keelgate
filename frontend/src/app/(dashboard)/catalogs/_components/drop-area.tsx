'use client';

/** @tier 3 — skills-scoped. Where a folder, .zip or .skill file is dropped or chosen. */

import { useRef, useState } from 'react';
import { Button, Card, CardContent, Input, Stack, Text } from '@keelgate/hades';
import { chosenFiles, droppedFiles, type UploadFile } from '../_utils/upload-files';

export function DropArea({
  onFiles,
  disabled,
}: {
  onFiles: (files: UploadFile[]) => void;
  disabled: boolean;
}) {
  const [over, setOver] = useState(false);
  const fileInput = useRef<HTMLInputElement>(null);
  const folderInput = useRef<HTMLInputElement>(null);

  const chosen = (input: HTMLInputElement) => {
    const files = chosenFiles(input.files ?? []);
    // So that the same choice made again is heard again.
    input.value = '';
    if (files.length > 0) onFiles(files);
  };

  return (
    <Card
      transparent
      data-slot="skill-drop-area"
      data-over={over}
      style={{ borderStyle: 'dashed', ...(over && { borderColor: 'var(--color-accent)' }) }}
      onDragOver={(e) => {
        e.preventDefault();
        setOver(true);
      }}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setOver(false);
      }}
      onDrop={(e) => {
        e.preventDefault();
        setOver(false);
        if (!disabled) void droppedFiles(e.dataTransfer).then(onFiles);
      }}
    >
      <CardContent padded>
        <Stack gap="cozy" align="center" textAlign="center">
          <Text size="supporting" color="muted">
            Drop a skill or plugin folder, a .zip or a .skill file here
          </Text>
          <Stack direction="horizontal" gap="snug" wrap justify="center">
            <Button
              variant="outline"
              size="sm"
              disabled={disabled}
              onClick={() => folderInput.current?.click()}
            >
              Choose folder
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={disabled}
              onClick={() => fileInput.current?.click()}
            >
              Choose file
            </Button>
          </Stack>
        </Stack>
        <Input
          ref={folderInput}
          type="file"
          hidden
          multiple
          aria-label="Folder to upload"
          {...{ webkitdirectory: '' }}
          onChange={(e) => chosen(e.currentTarget)}
        />
        <Input
          ref={fileInput}
          type="file"
          hidden
          aria-label="File to upload"
          accept=".zip,.skill"
          onChange={(e) => chosen(e.currentTarget)}
        />
      </CardContent>
    </Card>
  );
}

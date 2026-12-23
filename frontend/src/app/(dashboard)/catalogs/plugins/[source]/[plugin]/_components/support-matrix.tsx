'use client';

/** @tier 3 — catalogs/plugins-scoped. "What an agent gets": each kind of part against each harness. */

import {
  Card,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRoot,
  TableRow,
  Text,
  type StatusDotProps,
} from '@keelgate/hades';
import { BrandMark, useIsWide } from '@keelgate/components';
import { State } from './parts';
import { HARNESSES, type Cell, type MatrixRow } from './plugin-words';

const DOT: Record<Cell['state'], StatusDotProps['status']> = {
  yes: 'healthy',
  accepted: 'healthy',
  gateway: 'pending',
  accept: 'degraded',
  blocked: 'degraded',
  no: 'muted',
};

const PLAIN = { textTransform: 'none', letterSpacing: 'normal' } as const;

/** What every harness says alike is said once, beside the part. */
const shared = (cells: Cell[]) =>
  cells[0]!.notes.filter((note) => cells.every((cell) => cell.notes.includes(note)));

function Notes({ notes }: { notes: string[] }) {
  return notes.map((note) => (
    <Text key={note} size="caption" color="subtle">
      {note}
    </Text>
  ));
}

function Answer({ cell, said }: { cell: Cell; said: string[] }) {
  return (
    <Stack gap="tight" minWidth="none">
      <State dot={DOT[cell.state]}>{cell.word}</State>
      {cell.notes
        .filter((note) => !said.includes(note))
        .map((note) => (
          <Text key={note} size="caption" color="subtle">
            {note}
          </Text>
        ))}
    </Stack>
  );
}

function Harness({ id, name }: (typeof HARNESSES)[number]) {
  return (
    <Stack direction="horizontal" align="center" gap="tight">
      <BrandMark name={id} size="2xs" />
      <Text as="span" size="supporting" weight="emphasis" style={PLAIN}>
        {name}
      </Text>
    </Stack>
  );
}

export function SupportMatrix({ rows }: { rows: MatrixRow[] }) {
  const wide = useIsWide();
  if (rows.length === 0) {
    return (
      <Text size="supporting" color="muted">
        Nothing is known about its parts.
      </Text>
    );
  }
  if (!wide) {
    return (
      <Card column divide>
        {rows.map((row) => (
          <Stack
            key={row.key}
            gap="snug"
            paddingInline="comfortable"
            paddingBlock="cozy"
            role="group"
            aria-label={`${row.label}, ${row.count}`}
          >
            <Stack gap="tight">
              <Text size="supporting" weight="strong">
                {/* A space that does not break keeps the count with the last word. */}
                {row.label}
                {'\u00a0'}
                <Text as="span" size="supporting" color="subtle" tabular>
                  {row.count}
                </Text>
              </Text>
              <Notes notes={shared(row.cells)} />
            </Stack>
            {row.cells.map((cell, i) => (
              <Stack key={cell.harness} direction="horizontal" gap="cozy" align="start">
                <Stack shrink style={{ width: '7.5rem' }}>
                  <Harness {...HARNESSES[i]!} />
                </Stack>
                <Answer cell={cell} said={shared(row.cells)} />
              </Stack>
            ))}
          </Stack>
        ))}
      </Card>
    );
  }
  return (
    <Card>
      <TableRoot>
        <Table aria-label="What each harness does with each kind of part">
          <TableHeader>
            <TableRow>
              <TableHead>
                <Text as="span" size="supporting" color="muted" style={PLAIN}>
                  Part
                </Text>
              </TableHead>
              {HARNESSES.map((harness) => (
                <TableHead key={harness.id}>
                  <Harness {...harness} />
                </TableHead>
              ))}
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((row) => (
              <TableRow key={row.key}>
                <TableCell>
                  <Stack gap="tight">
                    <Text size="supporting" weight="emphasis">
                      {row.label}
                      {'\u00a0'}
                      <Text as="span" size="supporting" color="subtle" tabular>
                        {row.count}
                      </Text>
                    </Text>
                    <Notes notes={shared(row.cells)} />
                  </Stack>
                </TableCell>
                {row.cells.map((cell) => (
                  <TableCell key={cell.harness}>
                    <Answer cell={cell} said={shared(row.cells)} />
                  </TableCell>
                ))}
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </TableRoot>
    </Card>
  );
}

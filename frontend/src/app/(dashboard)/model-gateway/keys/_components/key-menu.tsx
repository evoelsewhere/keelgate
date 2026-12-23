/** @tier 3 — keys-scoped. The menu of one key's row. */
import Link from 'next/link';
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Icon,
  Separator,
  Stack,
} from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';

export interface KeyMenuProps {
  id: string;
  name: string;
  /** An expired or revoked key has only its logs left. */
  usable: boolean;
  disabled?: boolean;
  onEditScopes: () => void;
  onRevoke: () => void;
}

export function KeyMenu({
  id,
  name,
  usable,
  disabled = false,
  onEditScopes,
  onRevoke,
}: KeyMenuProps) {
  return (
    // A press here, or in the menu it opens, must not also open the row.
    <Stack onClick={(e) => e.stopPropagation()} align="end">
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label={`Actions for ${name}`}
            disabled={disabled}
          >
            <Icon name="more-horizontal" size="2xs" label="" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem asChild>
            <Link href={`${APP_ROUTES.modelGateway.logs}?key=${id}`}>View logs</Link>
          </DropdownMenuItem>
          {usable && (
            <>
              <DropdownMenuItem onSelect={onEditScopes}>Edit permissions</DropdownMenuItem>
              <Separator />
              <DropdownMenuItem tone="danger" onSelect={onRevoke}>
                Revoke key
              </DropdownMenuItem>
            </>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
    </Stack>
  );
}

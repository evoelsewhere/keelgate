/**
 * @tier 3 — model-gateway-scoped. An inline notice on a neutral surface with a small status dot,
 * for an error, a warning or a plain note. DESIGN.md keeps status colour to dots, so the notice is
 * never tinted. An error is announced to assistive technology; the others are read in order.
 * @promote-to-tier-2 if: a second feature area needs it.
 */
import { Card, CardContent, Stack, StatusDot, Text } from '@keelgate/hades';

export interface StatusNoticeProps {
  tone: 'error' | 'warning' | 'info';
  children: React.ReactNode;
}

const DOT = { error: 'error', warning: 'degraded', info: 'idle' } as const;

export function StatusNotice({ tone, children }: StatusNoticeProps) {
  return (
    <Card role={tone === 'error' ? 'alert' : 'note'} data-slot="status-notice" data-tone={tone}>
      <CardContent padded compact>
        <Stack direction="horizontal" align="start" gap="snug">
          <Stack paddingTop="tight" shrink>
            <StatusDot status={DOT[tone]} size="sm" aria-hidden />
          </Stack>
          <Stack gap="tight" minWidth="none" grow>
            {typeof children === 'string' ? (
              <Text size="supporting" color="muted">
                {children}
              </Text>
            ) : (
              children
            )}
          </Stack>
        </Stack>
      </CardContent>
    </Card>
  );
}

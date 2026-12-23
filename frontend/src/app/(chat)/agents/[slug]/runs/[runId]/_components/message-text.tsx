'use client';

/** @tier 3 — run-page-scoped. The words of a sent message, with its tags linked where the reader may open them. */

import { useEffect, useState, type HTMLAttributes, type ReactElement } from 'react';
import Link from 'next/link';
import { MentionChip, splitMentions } from '@keelgate/hades';
import { ApiRoute, APP_ROUTES } from '@keelgate/lib/routing';
import type { Mention } from '@keelgate/shared/api';
import { tagIcon } from '../../../../../_lib/tags';

/**
 * The console's page of a tagged run or agent. A tag names it by id and the page's address needs the
 * agent's slug, so it is read; a reader who may not see it gets no link.
 */
function useConsolePage({ kind, id }: Mention): string | null {
  const [href, setHref] = useState<string | null>(null);
  useEffect(() => {
    if (kind !== 'run' && kind !== 'agent') return;
    let gone = false;
    const url = kind === 'run' ? ApiRoute.runs.detail(id) : ApiRoute.agentTypes.detail(id);
    void fetch(url)
      .then(async (res) => {
        if (!res.ok) return;
        const body = (await res.json()) as {
          agent_type?: { slug?: string } | null;
          data?: { slug?: string };
        };
        const slug = kind === 'run' ? body.agent_type?.slug : body.data?.slug;
        if (gone || !slug) return;
        setHref(kind === 'run' ? APP_ROUTES.agents.run(slug, id) : APP_ROUTES.agents.detail(slug));
      })
      .catch(() => undefined);
    return () => {
      gone = true;
    };
  }, [kind, id]);
  return href;
}

function Tag({ mention }: { mention: Mention }) {
  const page = useConsolePage(mention);
  // Only an https address leaves the console.
  const outside = mention.url?.startsWith('https://') ? mention.url : null;
  let link: ReactElement<HTMLAttributes<HTMLElement>> | undefined;
  if (outside) link = <Link href={outside} target="_blank" rel="noreferrer" />;
  else if (page) link = <Link href={page} />;
  return <MentionChip label={mention.label} icon={tagIcon(mention.kind)} asChild={link} />;
}

export function MessageText({
  text,
  mentions,
}: {
  text: string;
  mentions?: Mention[] | undefined;
}) {
  if (!mentions?.length) return text;
  return splitMentions(
    text,
    mentions.map((m) => m.label),
  ).map((part, i) =>
    typeof part === 'string' ? part : <Tag key={i} mention={mentions[part.index]!} />,
  );
}

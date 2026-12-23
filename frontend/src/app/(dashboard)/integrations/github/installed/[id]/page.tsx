// GitHub returns here after the App was installed. The query it adds is not read.

import { GithubInstalled } from '../../../_components/github-installed';

export default async function GithubInstalledRoute({
  params,
}: {
  params: Promise<{ id: string }>;
}) {
  const { id } = await params;
  return <GithubInstalled key={id} id={id} />;
}

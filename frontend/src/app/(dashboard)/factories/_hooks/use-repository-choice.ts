'use client';

/** @tier 3: factories-scoped. The choice of a GitHub connection, one of its repositories and a branch, each read when it is asked for. */

import { useEffect, useState } from 'react';
import type { RepositoryBranches } from '@keelgate/shared/api';
import {
  readGitHubConnections,
  readRepositories,
} from '../../environments/_services/suggestions-api';
import { readBranches } from '../_services/factories-api';

export function useRepositoryChoice(onProblem: (message: string | null) => void) {
  /** null while the connections are read. */
  const [connections, setConnections] = useState<string[] | null>(null);
  const [connection, setConnection] = useState('');
  const [repositories, setRepositories] = useState<string[] | null>(null);
  const [repository, setRepository] = useState('');
  /** null while the branches of the chosen repository are read. */
  const [branches, setBranches] = useState<RepositoryBranches | null>(null);
  /** "" is the default branch, whatever its name is later. */
  const [branch, setBranch] = useState('');

  // The connections are read once.
  useEffect(() => {
    let open = true;
    void readGitHubConnections().then((names) => {
      if (!open) return;
      setConnections(names);
      setConnection(names[0] ?? '');
    });
    return () => {
      open = false;
    };
  }, []);

  useEffect(() => {
    if (!connection) return;
    let open = true;
    void readRepositories(connection).then((res) => {
      if (!open) return;
      setRepositories(res.ok ? res.data.repositories : []);
      if (!res.ok) onProblem(res.message);
    });
    return () => {
      open = false;
    };
  }, [connection, onProblem]);

  useEffect(() => {
    if (!connection || !repository) return;
    let open = true;
    void readBranches(connection, repository).then((res) => {
      if (!open) return;
      setBranches(res.ok ? res.data : { branches: [] });
      if (!res.ok) onProblem(res.message);
    });
    return () => {
      open = false;
    };
  }, [connection, repository, onProblem]);

  function chooseRepository(name: string) {
    setRepository(name);
    setBranches(null);
    setBranch('');
    onProblem(null);
  }

  function chooseConnection(name: string) {
    setConnection(name);
    setRepositories(null);
    chooseRepository('');
  }

  return {
    connections,
    connection,
    chooseConnection,
    repositories,
    repository,
    chooseRepository,
    branches,
    branch,
    setBranch,
  };
}

export type RepositoryChoice = ReturnType<typeof useRepositoryChoice>;

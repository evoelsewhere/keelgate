/** Story and test data for the sandbox images page: one image of each origin and state. */

import type { SandboxImage } from '@keelgate/shared/api';

const digest = (fill: string) => `sha256:${fill.repeat(64)}`;

export const IMAGE_LIST: SandboxImage[] = [
  {
    name: 'keelgate-base',
    description: 'The base image.',
    image: 'ghcr.io/evoelsewhere/keelgate-sandbox-base:1.0.0',
    digest: digest('a'),
    valid: true,
    warm: true,
    origin: 'builtin',
    environments: ['code-review'],
  },
  {
    name: 'acme-go',
    description: 'Go 1.26, buf and golangci-lint.',
    image: 'registry.acme.example/sandbox/go:1.26',
    digest: digest('b'),
    valid: true,
    warm: false,
    origin: 'file',
  },
  {
    name: 'payments-toolchain',
    description: 'Java 21 and Gradle for the payments services.',
    image: 'registry.acme.example/payments/sandbox-toolchain:2026.12',
    digest: digest('c'),
    valid: true,
    warm: false,
    warm_requested: true,
    origin: 'console',
    version: 3,
    has_credentials: true,
    registry_host: 'registry.acme.example',
    download_error: 'unauthorized: the token has expired',
    environments: ['payments-review', 'payments-build'],
  },
  {
    name: 'data-notebooks',
    description: '',
    image: 'registry.acme.example/data/notebooks:latest',
    digest: digest('d'),
    valid: false,
    problem: 'image runs as uid 0, want uid 100',
    warm: false,
    origin: 'console',
    version: 1,
  },
];

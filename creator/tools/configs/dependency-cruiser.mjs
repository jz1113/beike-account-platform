/** @type {import('dependency-cruiser').IConfiguration} */
export default {
  forbidden: [
    {
      name: 'shared-no-runtime',
      comment: 'cross-platform shared source may not depend on client or backend',
      severity: 'error',
      from: { path: '^src/shared/' },
      to: { path: '^src/(client|backend)/' },
    },
    {
      name: 'no-orphans',
      comment: 'every source file must be imported, except entrypoints and tests',
      severity: 'error',
      from: {
        orphan: true,
        pathNot: [
          '\\.test\\.tsx?$',
          '(^|/)main\\.tsx$',
          '(^|/)vite-env\\.d\\.ts$',
          '^src/client/public/',
        ],
      },
      to: {},
    },
    {
      name: 'shared-no-features',
      comment: 'shared/ may not import feature slices',
      severity: 'error',
      from: { path: '^src/client/shared' },
      to: { path: '^src/client/features' },
    },
    {
      name: 'no-circular',
      comment: 'forbid file-level cycles. lint:boundaries checks sibling-directory cycles with a ratchet',
      severity: 'error',
      from: {},
      to: { circular: true },
    },
  ],
  options: {
    doNotFollow: { path: 'node_modules' },
    exclude: { path: '\\.go$' },
    tsConfig: { fileName: 'tsconfig.json' },
    tsPreCompilationDeps: true,
  },
};

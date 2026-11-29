import { spawnSync } from 'node:child_process';
import { resolveGo } from '../creator/tools/scripts/common/go-toolchain.mjs';

const go = resolveGo(new URL('../backend/go.mod', import.meta.url));
const result = spawnSync(go, process.argv.slice(2), {
  cwd: new URL('../backend/', import.meta.url),
  stdio: 'inherit',
});
if (result.error) throw result.error;
process.exitCode = result.status ?? 1;

import { spawnSync } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { expect, it } from 'vitest';

const python = process.platform === 'win32' ? 'python' : 'python3';
const available = spawnSync(python, ['--version']).status === 0;

it.skipIf(!available)('imports only active model caches, preserves links, detects conflicts and keeps downloads in the model directory', () => {
  const directory = mkdtempSync(path.join(tmpdir(), 'beike-models-'));
  try {
    const result = spawnSync(python, ['-B', '-c', `
import os, sys
from pathlib import Path
sys.path.insert(0, str(Path.cwd() / 'tools/scripts/common'))
import local_models as models
root = Path(sys.argv[1]).resolve()
os.environ['BEIKE_MODELS_DIR'] = str(root / 'managed')
old = root / 'old'
name = 'models--' + models.HF_MODELS[0].replace('/', '--')
repo = old / name
(repo / 'blobs').mkdir(parents=True)
(repo / 'snapshots' / 'revision').mkdir(parents=True)
(repo / 'refs').mkdir()
(repo / 'blobs' / 'weights').write_bytes(b'weights')
(repo / 'blobs' / 'unfinished.incomplete').write_bytes(b'partial')
snapshot = repo / 'snapshots' / 'revision' / 'model.safetensors'
try:
    snapshot.symlink_to('../../blobs/weights')
    supports_links = True
except OSError:
    snapshot.write_bytes(b'weights')
    supports_links = False
(repo / 'refs' / 'main').write_text('revision')
(old / 'models--unrelated--model').mkdir()
assert models.import_huggingface_cache(old) == [models.HF_MODELS[0]]
destination = root / 'managed' / 'huggingface' / 'hub'
copied = destination / name / 'snapshots' / 'revision' / 'model.safetensors'
assert copied.read_bytes() == b'weights'
assert not (destination / name / 'blobs' / 'unfinished.incomplete').exists()
assert not (destination / 'models--unrelated--model').exists()
assert (repo / 'blobs' / 'weights').read_bytes() == b'weights'
models.import_huggingface_cache(old)
(repo / 'blobs' / 'weights').write_bytes(b'different')
try:
    models.import_huggingface_cache(old)
    raise AssertionError('conflicting model was overwritten')
except RuntimeError:
    assert copied.read_bytes() == b'weights'
outside = root / 'outside'
outside.write_bytes(b'private')
if supports_links:
    (repo / 'snapshots' / 'revision' / 'escape').symlink_to(outside)
    try:
        models.import_huggingface_cache(old)
        raise AssertionError('external link was accepted')
    except ValueError:
        pass
os.environ['HF_HOME'] = str(root / 'global-cache')
assert models.configure_model_cache() == destination
for key in ['HF_HOME', 'HF_HUB_CACHE', 'TRANSFORMERS_CACHE', 'TORCH_HOME', 'HF_XET_CACHE']:
    Path(os.environ[key]).relative_to(root / 'managed')
os.environ['BEIKE_MODELS_DIR'] = 'models/custom'
assert models.models_directory() == models.ROOT / 'models/custom'
os.environ['BEIKE_MODELS_DIR'] = '  '
assert models.models_directory() == models.ROOT / 'models'
` , directory], { encoding: 'utf8', timeout: 20000 });
    expect(result.status, result.stderr || result.stdout).toBe(0);
  } finally {
    rmSync(directory, { recursive: true, force: true });
  }
});

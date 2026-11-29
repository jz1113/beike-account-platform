import { spawnSync } from 'node:child_process';
import { existsSync, mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { expect, it } from 'vitest';

it('prints CLI help without loading the model runtime or creating its cache', () => {
  const directory = mkdtempSync(join(tmpdir(), 'beike-depth-help-'));
  const cache = join(directory, 'models');
  try {
    const cli = fileURLToPath(new URL('infer_video_depth.py', import.meta.url));
    const result = spawnSync(process.platform === 'win32' ? 'python' : 'python3', [cli, '--help'], {
      encoding: 'utf8',
      env: { ...process.env, BEIKE_MODELS_DIR: cache, PYTHONDONTWRITEBYTECODE: '1' },
      timeout: 10000,
    });
    expect(result.status, result.stderr).toBe(0);
    expect(result.stdout).toContain('--input-image');
    expect(existsSync(cache)).toBe(false);
  } finally {
    rmSync(directory, { recursive: true, force: true });
  }
});

it.each([
  { vision: true, schema: true },
  { vision: false, schema: true },
  { vision: true, schema: false },
])('checks the actual vision and schema imports without weights ($vision, $schema)', ({ vision, schema }) => {
  const script = `
import contextlib, io, json, os, sys, tempfile, types
sys.path.insert(0, sys.argv[1])
for name in ("cv2", "numpy", "PIL", "scipy", "scipy.ndimage", "torch", "transformers", "pydantic"):
    sys.modules[name] = types.ModuleType(name)
sys.modules["PIL"].Image = object()
sys.modules["scipy.ndimage"].median_filter = object()
if sys.argv[2] == "true":
    for name in ("AutoImageProcessor", "AutoModelForDepthEstimation", "AutoModelForSemanticSegmentation"):
        setattr(sys.modules["transformers"], name, object())
if sys.argv[3] == "true":
    sys.modules["pydantic"].BaseModel = object()
    sys.modules["pydantic"].model_validator = object()
with tempfile.TemporaryDirectory(prefix="beike-depth-check-") as directory:
    os.environ["BEIKE_MODELS_DIR"] = directory
    import depth_runtime
    output = io.StringIO()
    with contextlib.redirect_stdout(output):
        code = depth_runtime.check_env()
    print(json.dumps({"code": code, "details": json.loads(output.getvalue())}))
`;
  const result = spawnSync(process.platform === 'win32' ? 'python' : 'python3', ['-c', script,
    fileURLToPath(new URL('.', import.meta.url)), String(vision), String(schema)], { encoding: 'utf8', timeout: 10000 });
  expect(result.status, result.stderr).toBe(0);
  const { code, details } = JSON.parse(result.stdout);
  expect(code).toBe(vision && schema ? 0 : 1);
  expect(details.depthModelReady).toBe(vision && schema);
  expect(details.transformers).toBe(vision);
  expect(details.pydantic).toBe(schema);
  if (!vision) expect(details.errors.transformers).toContain('AutoImageProcessor');
  if (!schema) expect(details.errors.pydantic).toContain('BaseModel');
});

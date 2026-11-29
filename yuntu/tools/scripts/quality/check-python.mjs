import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const script = String.raw`
import ast
from pathlib import Path

scripts = Path("tools/scripts")
files = sorted([*scripts.glob("depth/*.py"), *scripts.glob("ocr/*.py"), scripts / "common/local_models.py"])
errors = []
for path in files:
    source = path.read_text(encoding="utf-8")
    try:
        compile(source, str(path), "exec")
        tree = ast.parse(source, filename=str(path))
    except SyntaxError as error:
        errors.append(f"{path}:{error.lineno}: {error.msg}")
        continue
    for node in ast.walk(tree):
        if not isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef)):
            continue
        params = node.args
        args = [*params.posonlyargs, *params.args, *params.kwonlyargs, params.vararg, params.kwarg]
        missing = [arg.arg for arg in args if arg and arg.arg not in ("self", "cls") and arg.annotation is None]
        if node.returns is None:
            missing.append("return")
        if missing:
            errors.append(f"{path}:{node.lineno}: {node.name} missing annotations ({', '.join(missing)})")
if errors:
    raise SystemExit("\n".join(errors))
print(f"[python] Syntax and function annotations checked for {len(files)} local model scripts")
`;

const python = process.platform === 'win32' ? 'python' : 'python3';
const result = spawnSync(python, ['-c', script], {
  cwd: fileURLToPath(new URL('../../..', import.meta.url)),
  stdio: 'inherit',
});
if (result.error) console.error('[python]', result.error.message);
process.exitCode = result.status ?? 1;

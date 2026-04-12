import asyncio
import inspect
import io
import json
import traceback
from contextlib import redirect_stdout, redirect_stderr
from typing import Any, Dict

Args = Dict[str, Any]
Output = Dict[str, Any]


async def _run_user_code(code: str, args_json: str) -> dict:
    namespace: Dict[str, Any] = {
        "__builtins__": __builtins__,
        "Args": Args,
        "Output": Output,
        "asyncio": asyncio,
        "inspect": inspect,
    }

    exec(code, namespace, namespace)
    fn = namespace.get("main")
    if not callable(fn):
        raise RuntimeError("main function not found")

    args_obj = json.loads(args_json) if args_json else {}
    if inspect.iscoroutinefunction(fn):
        ret = await fn(args_obj)
    else:
        ret = fn(args_obj)

    return ret


async def _handle_one(req: dict) -> dict:
    code = req.get("code", "")
    args_json = req.get("args_json", "{}")
    if not isinstance(code, str) or not code.strip():
        return {"result_json": "", "stdout": "", "stderr": "", "error": "code is empty"}

    stdout_buf = io.StringIO()
    stderr_buf = io.StringIO()
    try:
        with redirect_stdout(stdout_buf), redirect_stderr(stderr_buf):
            ret = await _run_user_code(code, args_json)
        return {
            "result_json": json.dumps(ret, ensure_ascii=False),
            "stdout": stdout_buf.getvalue(),
            "stderr": stderr_buf.getvalue(),
            "error": "",
        }
    except Exception:
        tb = traceback.format_exc()
        stderr_buf.write(tb)
        return {
            "result_json": "",
            "stdout": stdout_buf.getvalue(),
            "stderr": stderr_buf.getvalue(),
            "error": str(tb.strip().splitlines()[-1]),
        }


async def main() -> None:
    while True:
        line = input()
        if not line:
            continue
        try:
            req = json.loads(line)
        except Exception:
            print(json.dumps({
                "result_json": "",
                "stdout": "",
                "stderr": "",
                "error": "invalid json request",
            }, ensure_ascii=False), flush=True)
            continue

        resp = await _handle_one(req)
        print(json.dumps(resp, ensure_ascii=False), flush=True)


if __name__ == "__main__":
    asyncio.run(main())

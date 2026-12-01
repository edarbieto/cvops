"""Compile Typst source in a short-lived, resource-limited child process (ADR-011).

CV YAML may carry raw Typst code, so compilation runs untrusted code. Typst already
confines file reads to the project root (an empty directory here) and only finds the
vendored packages; the child process adds what Typst cannot: a CPU, memory and
open-file budget, a wall-clock timeout, and an environment without the worker's
secrets, and package downloads routed to a dead proxy. Network isolation proper is the
deployment's job (an internal-only network).

Protocol: the parent runs ``python -I -c <bootstrap> <src dir> <fmt> <ppi> <packages>
<cpu_seconds> <memory_bytes>`` in an empty temporary directory, writes the source to
stdin and reads framed pages from stdout: each page is an 8-byte big-endian length
followed by its bytes. Exit code 2 means Typst rejected the source (stderr says why);
3 means the output is too large, 4 or a signal means a resource limit was hit, and any
other failure is a crash (retryable).
"""

from __future__ import annotations

import os
import pathlib
import struct
import subprocess
import sys
import tempfile

TIMEOUT_SECONDS = 30.0
MEMORY_BYTES = 1 << 30
MAX_OUTPUT_BYTES = 50 << 20
MAX_SOURCE_BYTES = 2 << 20
_OPEN_FILES = 256
_EXIT_INVALID = 2
_EXIT_TOO_LARGE = 3
_EXIT_MEMORY = 4
# Bootstrap that finds this package whether it is installed or only on the parent's
# PYTHONPATH (dev containers), which the isolated child (-I, clean env) would not see.
_BOOTSTRAP = (
    "import sys; sys.path.insert(0, sys.argv.pop(1)); "
    "from cvops_engine.sandbox import _child; sys.exit(_child(sys.argv[1:]))"
)
_SRC = os.fspath(pathlib.Path(__file__).resolve().parents[1])
_FRAME = struct.Struct(">Q")
# Typst downloads packages it cannot find locally; point every proxy variable at a
# closed port so that fails fast even where the network is reachable.
_DEAD_PROXY = "http://127.0.0.1:9"
_NO_NETWORK = {
    k: _DEAD_PROXY
    for k in ("HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "https_proxy", "http_proxy", "all_proxy")
}


class CompileError(Exception):
    """Typst rejected the source; the message is Typst's."""


class CompileLimitError(Exception):
    """The compilation ran out of time or memory, or produced too much output."""


def compile_typst(
    source: str,
    fmt: str,
    *,
    ppi: float | None = None,
    package_path: os.PathLike | str,
    timeout: float | None = None,
    memory: int | None = None,
) -> list[bytes]:
    """Compile ``source`` to ``fmt`` ("pdf" or "png") and return the output pages (one
    item for PDF). Raises CompileError, CompileLimitError, or RuntimeError when the child
    could not run at all."""
    if fmt not in ("pdf", "png"):
        raise ValueError(f"unsupported compile format {fmt!r}")
    timeout = TIMEOUT_SECONDS if timeout is None else timeout
    memory = MEMORY_BYTES if memory is None else memory
    data = source.encode("utf-8")
    if len(data) > MAX_SOURCE_BYTES:
        raise CompileLimitError("the CV is too large to compile")

    # A little above the wall-clock timeout, so a busy single thread meets the timeout
    # first; RLIMIT_CPU still catches multi-threaded burn within the window.
    cpu = int(timeout) + 2
    argv = [
        sys.executable, "-I", "-c", _BOOTSTRAP, _SRC,
        fmt, str(ppi or 0), os.fspath(package_path), str(cpu), str(memory),
    ]  # fmt: skip
    with tempfile.TemporaryDirectory(prefix="cvops-typst-") as workdir:
        env = {"HOME": workdir, "TMPDIR": workdir, "LANG": "C.UTF-8", "PATH": "/usr/bin:/bin"}
        env |= _NO_NETWORK
        try:
            proc = subprocess.run(
                argv,
                input=data,
                capture_output=True,
                cwd=workdir,
                env=env,
                timeout=timeout,
                check=False,
            )
        except subprocess.TimeoutExpired as exc:
            raise CompileLimitError("the CV took too long to compile") from exc
        except OSError as exc:
            raise RuntimeError(f"cannot start the Typst compiler: {exc}") from exc

    stderr = proc.stderr.decode("utf-8", "replace").strip()
    if proc.returncode == _EXIT_INVALID:
        raise CompileError(stderr[-2000:] or "typst rejected the document")
    if proc.returncode == _EXIT_TOO_LARGE:
        raise CompileLimitError("the compiled CV is too large")
    if proc.returncode == _EXIT_MEMORY or proc.returncode < 0:
        # MemoryError, or killed by a signal: RLIMIT_CPU (SIGXCPU/SIGKILL) or an aborted
        # allocation under RLIMIT_AS (SIGABRT).
        raise CompileLimitError("the CV used too much time or memory to compile")
    if proc.returncode != 0:
        raise RuntimeError(f"the Typst compiler failed (exit {proc.returncode}): {stderr[-500:]}")
    return _unframe(proc.stdout)


def _unframe(out: bytes) -> list[bytes]:
    pages, pos = [], 0
    while pos < len(out):
        (size,) = _FRAME.unpack_from(out, pos)
        pos += _FRAME.size
        pages.append(out[pos : pos + size])
        pos += size
    if not pages or pos != len(out):
        raise RuntimeError("malformed output from the Typst compiler")
    return pages


def _child(args: list[str]) -> int:
    import resource

    fmt, ppi, packages, cpu, memory = args[0], float(args[1]), args[2], int(args[3]), int(args[4])
    # Limits first: nothing untrusted has been read yet.
    resource.setrlimit(resource.RLIMIT_CPU, (cpu, cpu + 1))
    resource.setrlimit(resource.RLIMIT_AS, (memory, memory))
    resource.setrlimit(resource.RLIMIT_NOFILE, (_OPEN_FILES, _OPEN_FILES))
    resource.setrlimit(resource.RLIMIT_CORE, (0, 0))

    import rendercv_fonts
    import typst

    source = sys.stdin.buffer.read(MAX_SOURCE_BYTES + 1)
    os.makedirs("root")
    os.makedirs("cache")
    try:
        compiler = typst.Compiler(
            root="root",
            font_paths=list(rendercv_fonts.paths_to_font_folders),
            ignore_system_fonts=True,
            package_path=packages,
            package_cache_path="cache",
        )
        out = compiler.compile(input=source, format=fmt, ppi=ppi or None)
    except MemoryError:
        return _EXIT_MEMORY
    except Exception as exc:  # typst raises its own error types for invalid documents
        sys.stderr.write(str(exc))
        return _EXIT_INVALID
    pages = [out] if isinstance(out, bytes) else list(out or [])
    if not pages:
        sys.stderr.write("typst returned no output")
        return _EXIT_INVALID
    if sum(len(p) for p in pages) > MAX_OUTPUT_BYTES:
        return _EXIT_TOO_LARGE
    w = sys.stdout.buffer
    for page in pages:
        w.write(_FRAME.pack(len(page)))
        w.write(page)
    w.flush()
    return 0

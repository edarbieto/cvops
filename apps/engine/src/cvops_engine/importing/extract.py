"""Read an uploaded CV (PDF or image) in a short-lived, resource-limited child process.

Uploaded files are untrusted, and PDFium and image decoders are native code: like Typst
compilation (``sandbox``), the parsing runs in a child with a CPU, memory and open-file
budget, a wall-clock timeout and an environment without the worker's secrets.

A PDF with a text layer yields its text; a scanned PDF (little or no text) yields its
pages as JPEG images, and so does an image file. The model reads either (ADR-014).

Protocol: the parent runs ``python -I -c <bootstrap> <src dir> <media type> <cpu_seconds>
<memory_bytes>``, writes the file to stdin and reads one JSON object from stdout:
``{"text": str, "pages": n}`` or ``{"images": [base64 JPEG, ...], "pages": n}``. Exit code
2 means the file cannot be read (stderr says why), 3 that it has too many pages, 4 or a
signal that a resource limit was hit.
"""

from __future__ import annotations

import base64
import dataclasses
import io
import json
import os
import pathlib
import subprocess
import sys
import tempfile

MEDIA_TYPES = ("application/pdf", "image/png", "image/jpeg", "image/webp")
MAX_FILE_BYTES = 5 << 20
MAX_PAGES = 8
TIMEOUT_SECONDS = 60.0
MEMORY_BYTES = 1 << 30
# Below this many characters per page a PDF is taken for a scan and read as images.
MIN_TEXT_PER_PAGE = 100
# Page images: enough for small print, small enough to keep each image ~1-2k tokens.
RENDER_DPI = 150
MAX_IMAGE_SIDE = 1600
MAX_IMAGE_PIXELS = 40_000_000
_OPEN_FILES = 64
_EXIT_UNREADABLE = 2
_EXIT_TOO_MANY_PAGES = 3
_EXIT_MEMORY = 4
_BOOTSTRAP = (
    "import sys; sys.path.insert(0, sys.argv.pop(1)); "
    "from cvops_engine.importing.extract import _child; sys.exit(_child(sys.argv[1:]))"
)
_SRC = os.fspath(pathlib.Path(__file__).resolve().parents[2])


class Unreadable(Exception):
    """The file is not a CV this can read: damaged, encrypted, empty or too long."""


@dataclasses.dataclass(frozen=True)
class Source:
    pages: int
    text: str = ""  # the PDF's text layer, when it has one
    images: tuple[bytes, ...] = ()  # JPEG pages otherwise

    @property
    def scanned(self) -> bool:
        return bool(self.images)


def read(data: bytes, media_type: str) -> Source:
    """Read ``data`` (one of MEDIA_TYPES). Raises Unreadable, or RuntimeError when the
    child could not run at all."""
    if media_type not in MEDIA_TYPES:
        raise Unreadable(f"unsupported file type {media_type!r}")
    if not data:
        raise Unreadable("the file is empty")
    if len(data) > MAX_FILE_BYTES:
        raise Unreadable("the file is larger than 5 MB")
    cpu = int(TIMEOUT_SECONDS) + 2
    argv = [sys.executable, "-I", "-c", _BOOTSTRAP, _SRC, media_type, str(cpu), str(MEMORY_BYTES)]
    with tempfile.TemporaryDirectory(prefix="cvops-import-") as workdir:
        env = {"HOME": workdir, "TMPDIR": workdir, "LANG": "C.UTF-8", "PATH": "/usr/bin:/bin"}
        try:
            proc = subprocess.run(
                argv,
                input=data,
                capture_output=True,
                cwd=workdir,
                env=env,
                timeout=TIMEOUT_SECONDS,
                check=False,
            )
        except subprocess.TimeoutExpired as exc:
            raise Unreadable("the file took too long to read") from exc
        except OSError as exc:
            raise RuntimeError(f"cannot start the file reader: {exc}") from exc
    stderr = proc.stderr.decode("utf-8", "replace").strip()
    if proc.returncode == _EXIT_UNREADABLE:
        raise Unreadable(stderr[-500:] or "the file cannot be read")
    if proc.returncode == _EXIT_TOO_MANY_PAGES:
        raise Unreadable(f"the file has more than {MAX_PAGES} pages")
    if proc.returncode == _EXIT_MEMORY or proc.returncode < 0:
        raise Unreadable("the file used too much time or memory to read")
    if proc.returncode != 0:
        raise RuntimeError(f"the file reader failed (exit {proc.returncode}): {stderr[-500:]}")
    out = json.loads(proc.stdout)
    images = tuple(base64.b64decode(i) for i in out.get("images", ()))
    return Source(pages=int(out["pages"]), text=out.get("text", ""), images=images)


def _child(args: list[str]) -> int:
    import resource

    media_type, cpu, memory = args[0], int(args[1]), int(args[2])
    resource.setrlimit(resource.RLIMIT_CPU, (cpu, cpu + 1))
    resource.setrlimit(resource.RLIMIT_AS, (memory, memory))
    resource.setrlimit(resource.RLIMIT_NOFILE, (_OPEN_FILES, _OPEN_FILES))
    resource.setrlimit(resource.RLIMIT_CORE, (0, 0))

    data = sys.stdin.buffer.read(MAX_FILE_BYTES + 1)
    try:
        if media_type == "application/pdf":
            out = _read_pdf(data)
        else:
            out = {"images": [_encode(_open_image(data))], "pages": 1}
    except MemoryError:
        return _EXIT_MEMORY
    except _TooManyPages:
        return _EXIT_TOO_MANY_PAGES
    except Exception as exc:  # any decoder error: the file is not readable
        sys.stderr.write(f"the file cannot be read: {exc}"[:500])
        return _EXIT_UNREADABLE
    sys.stdout.write(json.dumps(out, ensure_ascii=False))
    sys.stdout.flush()
    return 0


class _TooManyPages(Exception):
    pass


def _read_pdf(data: bytes) -> dict:
    import pypdfium2 as pdfium

    pdf = pdfium.PdfDocument(data)  # raises for damaged or password-protected files
    n = len(pdf)
    if n == 0:
        raise ValueError("the PDF has no pages")
    if n > MAX_PAGES:
        raise _TooManyPages
    texts = []
    for page in pdf:
        texts.append(page.get_textpage().get_text_bounded().replace("\r\n", "\n"))
    text = "\n\n".join(t.strip() for t in texts).strip()
    if sum(len("".join(t.split())) for t in texts) >= MIN_TEXT_PER_PAGE * n:
        return {"text": text, "pages": n}
    scale = RENDER_DPI / 72
    images = [_encode(page.render(scale=scale).to_pil()) for page in pdf]
    return {"images": images, "pages": n}


def _open_image(data: bytes):
    from PIL import Image, ImageOps

    Image.MAX_IMAGE_PIXELS = MAX_IMAGE_PIXELS  # larger images raise instead of decoding
    image = Image.open(io.BytesIO(data))
    if image.format not in ("PNG", "JPEG", "WEBP"):
        raise ValueError(f"unexpected image format {image.format}")
    return ImageOps.exif_transpose(image)


def _encode(image) -> str:
    image = image.convert("RGB")
    image.thumbnail((MAX_IMAGE_SIDE, MAX_IMAGE_SIDE))
    buf = io.BytesIO()
    image.save(buf, "JPEG", quality=85)
    return base64.b64encode(buf.getvalue()).decode()

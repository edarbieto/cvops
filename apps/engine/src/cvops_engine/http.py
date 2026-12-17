"""Internal HTTP service. Reachable only from the API on the private network."""

from fastapi import FastAPI
from fastapi.concurrency import run_in_threadpool
from fastapi.responses import FileResponse, JSONResponse, Response
from pydantic import BaseModel

from cvops_engine import assets, canonical, engine_version, render, sample


class ContentRequest(BaseModel):
    content: str


class SampleRequest(BaseModel):
    name: str = ""
    locale: str = "en"
    theme: str = "classic"


def _too_large() -> JSONResponse:
    return JSONResponse(
        status_code=413,
        content={"error": {"code": "CONTENT_TOO_LARGE", "message": "YAML exceeds 256 KB"}},
    )


def create_app() -> FastAPI:
    render.ensure_empty_workdir()
    app = FastAPI(title="cvops-engine", docs_url=None, redoc_url=None, openapi_url=None)

    @app.get("/healthz")
    def healthz() -> dict[str, str]:
        return {"status": "ok", "engine_version": engine_version()}

    @app.post("/internal/render/typst")
    async def render_typst(req: ContentRequest):
        try:
            result = await run_in_threadpool(render.render_typst, req.content)
        except render.ContentTooLargeError:
            return _too_large()
        return {"typst": result.typst, "diagnostics": [d.as_dict() for d in result.diagnostics]}

    @app.post("/internal/validate")
    async def validate(req: ContentRequest):
        try:
            result = await run_in_threadpool(render.validate, req.content)
        except render.ContentTooLargeError:
            return _too_large()
        return {
            "valid": result.valid,
            "diagnostics": [d.as_dict() for d in result.diagnostics],
            "engine_version": engine_version(),
            # What the API stores when it saves this content (see canonical.py).
            "content": canonical.format_yaml(req.content),
        }

    @app.post("/internal/format")
    async def format_content(req: ContentRequest):
        if len(req.content.encode()) > render.MAX_CONTENT_BYTES:
            return _too_large()
        return {"content": await run_in_threadpool(canonical.format_yaml, req.content)}

    @app.post("/internal/sample")
    def new_sample(req: SampleRequest):
        try:
            return {"content": sample.sample_yaml(req.name[:200], req.locale, req.theme)}
        except ValueError:
            return JSONResponse(
                status_code=422,
                content={"error": {"code": "THEME_INVALID", "message": "unknown theme"}},
            )

    @app.get("/internal/assets/manifest")
    def assets_manifest() -> dict:
        return assets.manifest()

    @app.get("/internal/assets/{path:path}")
    def asset(path: str):
        file = assets.resolve(path)
        if file is None:
            return JSONResponse(status_code=404, content={"error": {"code": "NOT_FOUND"}})
        if isinstance(file, bytes):
            return Response(file, media_type=_media_type(path))
        return FileResponse(file, media_type=_media_type(path))

    return app


def _media_type(path: str) -> str:
    if path.endswith(".json"):
        return "application/json"
    if path.endswith((".ttf", ".otf")):
        return "font/ttf" if path.endswith(".ttf") else "font/otf"
    if path.endswith((".typ", ".toml", ".txt")) or path.endswith(("LICENSE", "README")):
        return "text/plain; charset=utf-8"
    return "application/octet-stream"

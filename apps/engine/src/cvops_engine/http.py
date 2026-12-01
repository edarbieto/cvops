"""Internal HTTP service. Reachable only from the API on the private network."""

from fastapi import FastAPI
from fastapi.concurrency import run_in_threadpool
from fastapi.responses import FileResponse, JSONResponse
from pydantic import BaseModel

from cvops_engine import assets, engine_version, locales, render, sample


class ContentRequest(BaseModel):
    content: str


class ValidateRequest(ContentRequest):
    # The primary locale's content when ``content`` is a secondary locale (ADR-007).
    primary_content: str | None = None


class SampleRequest(BaseModel):
    name: str = ""
    locale: str = "en"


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
    async def validate(req: ValidateRequest):
        try:
            result = await run_in_threadpool(render.validate, req.content)
            structure = None
            if req.primary_content is not None and result.valid:
                structure = await run_in_threadpool(
                    locales.check_structure, req.content, req.primary_content
                )
        except render.ContentTooLargeError:
            return _too_large()
        body = {
            "valid": result.valid,
            "diagnostics": [d.as_dict() for d in result.diagnostics],
            "engine_version": engine_version(),
        }
        if structure is not None:
            body["structure"] = {
                "valid": structure.valid,
                "diagnostics": [d.as_dict() for d in structure.diagnostics],
                "translations": [t.as_dict() for t in structure.translations],
            }
        return body

    @app.post("/internal/sample")
    def new_sample(req: SampleRequest) -> dict[str, str]:
        return {"content": sample.sample_yaml(req.name[:200], req.locale)}

    @app.get("/internal/assets/manifest")
    def assets_manifest() -> dict:
        return assets.manifest()

    @app.get("/internal/assets/{path:path}")
    def asset(path: str):
        file = assets.resolve(path)
        if file is None:
            return JSONResponse(status_code=404, content={"error": {"code": "NOT_FOUND"}})
        return FileResponse(file, media_type=_media_type(path))

    return app


def _media_type(path: str) -> str:
    if path.endswith((".ttf", ".otf")):
        return "font/ttf" if path.endswith(".ttf") else "font/otf"
    if path.endswith((".typ", ".toml", ".txt")) or path.endswith("LICENSE"):
        return "text/plain; charset=utf-8"
    return "application/octet-stream"

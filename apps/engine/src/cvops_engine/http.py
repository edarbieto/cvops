"""Internal HTTP service. Reachable only from the API on the private network."""

from fastapi import FastAPI
from fastapi.concurrency import run_in_threadpool
from fastapi.responses import JSONResponse
from pydantic import BaseModel

from cvops_engine import engine_version, render, sample


class ContentRequest(BaseModel):
    content: str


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
    async def validate(req: ContentRequest):
        try:
            result = await run_in_threadpool(render.validate, req.content)
        except render.ContentTooLargeError:
            return _too_large()
        return {"valid": result.valid, "diagnostics": [d.as_dict() for d in result.diagnostics]}

    @app.post("/internal/sample")
    def new_sample(req: SampleRequest) -> dict[str, str]:
        return {"content": sample.sample_yaml(req.name[:200], req.locale)}

    return app

"""Internal HTTP service. Reachable only from the API on the private network."""

from fastapi import FastAPI

from cvops_engine import engine_version


def create_app() -> FastAPI:
    app = FastAPI(title="cvops-engine", docs_url=None, redoc_url=None, openapi_url=None)

    @app.get("/healthz")
    def healthz() -> dict[str, str]:
        return {"status": "ok", "engine_version": engine_version()}

    return app

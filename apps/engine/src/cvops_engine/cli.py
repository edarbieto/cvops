"""Command-line entrypoint: `cvops-engine http` or `cvops-engine worker`."""

import argparse
import logging
import os
import signal
import sys

import uvicorn


def main(argv: list[str] | None = None) -> None:
    parser = argparse.ArgumentParser(prog="cvops-engine")
    sub = parser.add_subparsers(dest="command", required=True)

    http = sub.add_parser("http", help="run the internal HTTP service")
    http.add_argument("--host", default=os.environ.get("ENGINE_HOST", "0.0.0.0"))
    http.add_argument("--port", type=int, default=int(os.environ.get("ENGINE_PORT", "8000")))
    # Rendering is CPU-bound Python: one process uses one core at most.
    http.add_argument(
        "--workers", type=int, default=int(os.environ.get("ENGINE_HTTP_WORKERS", "2"))
    )

    worker = sub.add_parser("worker", help="run queued tasks from PostgreSQL")
    worker.add_argument(
        "--concurrency", type=int, default=int(os.environ.get("WORKER_CONCURRENCY", "2"))
    )

    args = parser.parse_args(argv)
    log_level = os.environ.get("ENGINE_LOG_LEVEL", "info")

    if args.command == "http":
        uvicorn.run(
            "cvops_engine.http:create_app",
            factory=True,
            host=args.host,
            port=args.port,
            workers=max(1, args.workers),
            log_level=log_level.lower(),
        )
    elif args.command == "worker":
        _run_worker(args.concurrency, log_level)


def _run_worker(concurrency: int, log_level: str) -> None:
    import pathlib

    from cvops_engine import ai_quota, render
    from cvops_engine.artifacts import ExportHandler, parse_ttl
    from cvops_engine.importing import task as importing
    from cvops_engine.tailoring import task as tailoring
    from cvops_engine.translation import providers
    from cvops_engine.translation.task import TranslateHandler
    from cvops_engine.worker import Worker

    logging.basicConfig(
        level=log_level.upper(), format="%(asctime)s %(levelname)s %(name)s: %(message)s"
    )
    database_url = os.environ.get("DATABASE_URL")
    if not database_url:
        sys.exit("DATABASE_URL is required")

    try:
        ttl = parse_ttl(os.environ.get("ARTIFACT_TTL"))
    except ValueError as exc:
        sys.exit(str(exc))
    try:
        provider = providers.from_env()
        monthly_tokens = int(
            os.environ.get("AI_MONTHLY_TOKENS_PER_USER", str(ai_quota.DEFAULT_MONTHLY_TOKENS))
        )
        if monthly_tokens < 0:
            raise ValueError("AI_MONTHLY_TOKENS_PER_USER must be >= 0")
    except ValueError as exc:
        sys.exit(str(exc))
    artifacts_dir = pathlib.Path(os.environ.get("ARTIFACTS_DIR", "/data/artifacts")).resolve()
    artifacts_dir.mkdir(parents=True, exist_ok=True)
    render.ensure_empty_workdir()

    exports = ExportHandler(artifacts_dir, ttl)
    w = Worker(
        database_url,
        {
            "export": exports,
            "translate": TranslateHandler(provider, monthly_tokens),
            "import": importing.ImportHandler(provider, monthly_tokens),
            "tailor": tailoring.TailorHandler(provider, monthly_tokens),
        },
        concurrency=concurrency,
        maintenance=[exports.purge_expired, importing.forget, tailoring.forget],
    )
    stopping = False

    def on_signal(signum: int, _frame: object) -> None:
        nonlocal stopping
        if not stopping:
            stopping = True
            logging.getLogger(__name__).info("signal %d: stopping after current tasks", signum)
            w.request_stop()

    signal.signal(signal.SIGTERM, on_signal)
    signal.signal(signal.SIGINT, on_signal)
    w.start()
    w.wait()


if __name__ == "__main__":
    main()

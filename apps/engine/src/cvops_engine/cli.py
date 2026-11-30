"""Command-line entrypoint: `cvops-engine http`."""

import argparse
import os

import uvicorn


def main(argv: list[str] | None = None) -> None:
    parser = argparse.ArgumentParser(prog="cvops-engine")
    sub = parser.add_subparsers(dest="command", required=True)

    http = sub.add_parser("http", help="run the internal HTTP service")
    http.add_argument("--host", default=os.environ.get("ENGINE_HOST", "0.0.0.0"))
    http.add_argument("--port", type=int, default=int(os.environ.get("ENGINE_PORT", "8000")))

    args = parser.parse_args(argv)

    if args.command == "http":
        uvicorn.run(
            "cvops_engine.http:create_app",
            factory=True,
            host=args.host,
            port=args.port,
            log_level=os.environ.get("ENGINE_LOG_LEVEL", "info").lower(),
        )

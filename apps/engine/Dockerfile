# syntax=docker/dockerfile:1
FROM python:3.12-slim AS base
COPY --from=ghcr.io/astral-sh/uv:0.12.9 /uv /usr/local/bin/uv
ENV UV_PROJECT_ENVIRONMENT=/venv \
    UV_COMPILE_BYTECODE=1 \
    UV_LINK_MODE=copy \
    PATH="/venv/bin:$PATH" \
    CVOPS_TYPST_PACKAGES=/app/typst-packages
WORKDIR /app

# Development: dependencies only; source is bind-mounted by compose.
FROM base AS dev
COPY pyproject.toml uv.lock .python-version ./
RUN --mount=type=cache,target=/root/.cache/uv uv sync --frozen --no-install-project

# Production image.
FROM base AS prod
COPY pyproject.toml uv.lock .python-version ./
RUN --mount=type=cache,target=/root/.cache/uv uv sync --frozen --no-dev --no-install-project
COPY typst-packages ./typst-packages
COPY src ./src
RUN --mount=type=cache,target=/root/.cache/uv uv sync --frozen --no-dev \
    && useradd --system --uid 10001 cvops \
    && install -d -o cvops /data/artifacts
# A new named volume mounted here starts with this owner, so the worker can write to it.
USER cvops
# rendercv looks for template overrides in the working directory: keep it empty.
WORKDIR /var/empty
ENTRYPOINT ["cvops-engine"]
CMD ["http"]

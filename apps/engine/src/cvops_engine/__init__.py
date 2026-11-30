"""CVOps engine: rendering service and background worker built on rendercv."""

from importlib.metadata import version


def engine_version() -> str:
    """Return the pinned rendercv version this engine renders with."""
    return version("rendercv")

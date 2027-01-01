"""Selection of the backend implementation (Java vs Go event processor)."""

import os


def use_go_backend(value: str | None = None) -> bool:
    """Return True when the Go event processor is selected.

    ``USE_GO_APP`` defaults to false, preserving the legacy Java service.
    Values may arrive quoted from an env file, so quotes and whitespace are
    stripped before comparison.
    """
    if value is None:
        value = os.environ.get("USE_GO_APP", "false")
    normalized = str(value).strip().strip("\"'").strip().lower()
    return normalized in ("true", "1", "yes", "on")

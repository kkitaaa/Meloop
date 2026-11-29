import json
import logging
import os
import sys
import traceback
from contextvars import ContextVar
from datetime import UTC, datetime
from typing import Any

from numpy import record

REQUEST_CONTEXT: ContextVar[dict[str, Any] | None] = ContextVar("ml_request_context", default=None)
CONTEXT_FIELDS = (
    "request_id",
    "endpoint",
    "status",
    "duration_ms",
    "n_input_items",
    "n_results",
    "model_version",
)


class RequestContextFilter(logging.Filter):
    """Attach request-scoped metadata to log records without sharing it across requests."""

    def filter(self, record: logging.LogRecord) -> bool:
        context = REQUEST_CONTEXT.get() or {}
        record.service = "ml-service"

        for field in CONTEXT_FIELDS:
            if not hasattr(record, field):
                setattr(record, field, context.get(field))

        return True


class JsonLogFormatter(logging.Formatter):
    """Serialize log records as JSON while keeping request fields predictable."""

    def format(self, record: logging.LogRecord) -> str:
        payload = {
            "timestamp": datetime.fromtimestamp(record.created, tz=UTC)
            .isoformat(timespec="milliseconds")
            .replace("+00:00", "Z"),
            "level": record.levelname,
            "service": getattr(record, "service", "ml-service"),
            "event": record.getMessage(),
        }
        payload.update({field: getattr(record, field, None) for field in CONTEXT_FIELDS})

        if record.exc_info:
            exception_type, _, exception_traceback = record.exc_info
            payload["exception"] = {
                "type": exception_type.__name__ if exception_type else "Exception",
                "traceback": [
                    {
                        "function": frame.name,
                        "line": frame.lineno,
                    }
                    for frame in traceback.extract_tb(exception_traceback)
                ],
            }

        return json.dumps(payload, ensure_ascii=False, separators=(",", ":"))


def configure_logging() -> logging.Logger:
    level_name = os.getenv("LOG_LEVEL", "INFO").upper()
    level = getattr(logging, level_name, logging.INFO)

    handler = logging.StreamHandler(sys.stdout)
    handler.setFormatter(JsonLogFormatter())
    handler.addFilter(RequestContextFilter())

    logger = logging.getLogger("meloop.ml")
    logger.setLevel(level)
    logger.handlers.clear()
    logger.addHandler(handler)
    logger.propagate = False
    return logger

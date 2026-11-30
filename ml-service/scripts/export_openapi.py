"""Export the FastAPI application's OpenAPI schema to docs/ml-service-openapi.json.

Run from the ml-service directory:
    python scripts/export_openapi.py
"""

import json
from pathlib import Path

from app.main import app


def main() -> None:
    output_path = Path(__file__).resolve().parents[2] / "docs" / "ml-service-openapi.json"
    output_path.parent.mkdir(parents=True, exist_ok=True)
    schema = app.openapi()
    output_path.write_text(
        json.dumps(schema, ensure_ascii=False, indent=2) + "\n",
        encoding="utf-8",
    )
    print(f"OpenAPI exportado en: {output_path}")


if __name__ == "__main__":
    main()

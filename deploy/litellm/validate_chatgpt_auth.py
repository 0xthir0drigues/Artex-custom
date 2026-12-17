"""Validate the persisted ChatGPT/Codex credentials without exposing them."""

from __future__ import annotations

import json
import os
import stat
import sys
from pathlib import Path


MAX_AUTH_FILE_SIZE = 1024 * 1024


def fail(message: str) -> int:
    print(f"ChatGPT/Codex authentication is invalid: {message}", file=sys.stderr)
    return 1


def main() -> int:
    token_dir = Path(os.environ.get("CHATGPT_TOKEN_DIR", "/tokens/chatgpt"))
    auth_name = os.environ.get("CHATGPT_AUTH_FILE", "auth.json")

    # The filename is operator-controlled configuration, but it must remain a
    # filename so validation cannot escape the dedicated credential volume.
    if not auth_name or Path(auth_name).name != auth_name:
        return fail("CHATGPT_AUTH_FILE must be a filename")

    auth_file = token_dir / auth_name
    try:
        file_stat = auth_file.lstat()
    except OSError:
        return fail("credential file is missing or unreadable")

    if not stat.S_ISREG(file_stat.st_mode):
        return fail("credential path is not a regular file")
    if file_stat.st_size <= 0 or file_stat.st_size > MAX_AUTH_FILE_SIZE:
        return fail("credential file has an invalid size")

    try:
        with auth_file.open("r", encoding="utf-8") as handle:
            credentials = json.load(handle)
    except (OSError, UnicodeError, json.JSONDecodeError):
        return fail("credential file is not valid JSON")

    if not isinstance(credentials, dict):
        return fail("credential document must be a JSON object")
    for field in ("access_token", "refresh_token"):
        value = credentials.get(field)
        if not isinstance(value, str) or not value.strip():
            return fail(f"required field {field!r} is missing")

    return 0


if __name__ == "__main__":
    raise SystemExit(main())

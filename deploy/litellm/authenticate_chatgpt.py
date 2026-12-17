"""Run ChatGPT/Codex device authentication and verify persisted credentials."""

from __future__ import annotations

from litellm.llms.chatgpt.authenticator import Authenticator

from validate_chatgpt_auth import main as validate_auth


def main() -> int:
    Authenticator().get_access_token()
    validation_result = validate_auth()
    if validation_result != 0:
        return validation_result
    print("ChatGPT/Codex authentication saved and validated successfully.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

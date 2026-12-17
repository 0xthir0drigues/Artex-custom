"""Runtime regression test for mapping-shaped non-stream tool calls."""

import asyncio

from litellm.proxy.guardrails.guardrail_hooks.llm_shield_proxy.llm_shield_proxy import (
    LLMShieldProxyGuardrail,
)


async def main() -> None:
    guard = object.__new__(LLMShieldProxyGuardrail)
    guard.should_run_guardrail = lambda **_: True
    guard._session_id = lambda _: "test-session"

    async def rehydrate(texts, session_id):
        assert session_id == "test-session"
        return tuple(text.replace("ref_deadbeef", "target.example") for text in texts)

    guard._rehydrate = rehydrate
    response = {
        "choices": [
            {
                "message": {
                    "content": None,
                    "tool_calls": [
                        {
                            "id": "call_test",
                            "type": "function",
                            "function": {
                                "name": "inspect_target",
                                "arguments": '{"host":"ref_deadbeef"}',
                            },
                        }
                    ],
                }
            }
        ]
    }
    restored = await guard.async_post_call_success_hook({}, None, response)
    args = restored["choices"][0]["message"]["tool_calls"][0]["function"]["arguments"]
    assert args == '{"host":"target.example"}', args


asyncio.run(main())
print("PASS: mapping-shaped tool-call arguments were rehydrated")

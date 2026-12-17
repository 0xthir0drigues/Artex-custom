"""Patch LiteLLM 1.112.1's LLM Shield hook for mapping-shaped tool calls.

The ChatGPT subscription adapter uses the Responses API internally and can hand
the proxy post-call hook a Chat Completions-compatible response whose choices,
messages or function calls are plain dictionaries. The upstream hook uses
getattr() in that branch, so it skips those arguments and leaks ref_* stand-ins
to the caller. The helper functions already bundled with LiteLLM support both
objects and mappings; use them consistently.

This build step is deliberately strict. A future LiteLLM image whose source no
longer matches must fail the image build so the compatibility patch is reviewed
instead of silently becoming ineffective.
"""

from pathlib import Path


TARGET = Path(
    "/app/.venv/lib/python3.13/site-packages/litellm/proxy/guardrails/"
    "guardrail_hooks/llm_shield_proxy/llm_shield_proxy.py"
)

CHOICES_OLD = '''        choices: Final = attribute_items(response, "choices")
        if not choices:
            return response
'''

CHOICES_NEW = '''        # Native providers usually return a ModelResponse object, while
        # Responses-backed adapters can return a plain mapping. Support both.
        object_choices = tuple(attribute_items(response, "choices"))
        choices: Final = object_choices or tuple(read_list(response, "choices"))
        if not choices:
            return response
'''

OLD = '''        pending: Final[SlotSink] = []
        for choice in choices:
            message: object = getattr(choice, "message", None)
            if message is None:
                text = read_field(choice, "text")
                if isinstance(text, str) and text:
                    pending.append((text, functools.partial(write_field, choice, "text")))
                continue
            content = getattr(message, "content", None)
            if isinstance(content, str) and content:
                pending.append((content, functools.partial(setattr, message, "content")))
            pending.extend(_server_tool_call_slots(message))
            for tool_call in attribute_items(message, "tool_calls"):
                function: object = getattr(tool_call, "function", None)
                arguments = getattr(function, "arguments", None) if function is not None else None
                if isinstance(arguments, str) and arguments:
                    pending.append((arguments, functools.partial(setattr, function, "arguments")))
            legacy: object = getattr(message, "function_call", None)
            legacy_arguments = getattr(legacy, "arguments", None) if legacy is not None else None
            if isinstance(legacy_arguments, str) and legacy_arguments:
                pending.append((legacy_arguments, functools.partial(setattr, legacy, "arguments")))
'''

NEW = '''        pending: Final[SlotSink] = []
        for choice in choices:
            # Responses-backed ChatGPT deployments can yield mappings here even
            # though ordinary Chat Completions providers yield Pydantic objects.
            # read_field/write_field intentionally support both representations.
            message: object = read_field(choice, "message")
            if message is None:
                text = read_field(choice, "text")
                if isinstance(text, str) and text:
                    pending.append((text, functools.partial(write_field, choice, "text")))
                continue
            content = read_field(message, "content")
            if isinstance(content, str) and content:
                pending.append((content, functools.partial(write_field, message, "content")))
            pending.extend(_server_tool_call_slots(message))
            for tool_call in read_list(message, "tool_calls"):
                function: object = read_field(tool_call, "function")
                arguments = read_field(function, "arguments") if function is not None else None
                if isinstance(arguments, str) and arguments:
                    pending.append((arguments, functools.partial(write_field, function, "arguments")))
            legacy: object = read_field(message, "function_call")
            legacy_arguments = read_field(legacy, "arguments") if legacy is not None else None
            if isinstance(legacy_arguments, str) and legacy_arguments:
                pending.append((legacy_arguments, functools.partial(write_field, legacy, "arguments")))
'''


source = TARGET.read_text()
if NEW in source:
    raise SystemExit("LiteLLM LLM Shield mapping patch is already present upstream; review and remove the local patch")
if source.count(CHOICES_OLD) != 1 or source.count(OLD) != 1:
    raise SystemExit("unsupported LiteLLM LLM Shield source; compatibility patch did not match exactly")
TARGET.write_text(source.replace(CHOICES_OLD, CHOICES_NEW).replace(OLD, NEW))

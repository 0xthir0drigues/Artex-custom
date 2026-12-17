FROM ghcr.io/berriai/litellm:v1.112.1@sha256:2a7674629d3fe9307c7906a2d72488de6a875e27228fbe0332756753ec4d24b2

USER root
COPY deploy/litellm/patch_llm_shield_proxy.py /tmp/patch_llm_shield_proxy.py
RUN python3 /tmp/patch_llm_shield_proxy.py && rm -f /tmp/patch_llm_shield_proxy.py
COPY --chown=65532:65532 deploy/litellm/authenticate_chatgpt.py /app/authenticate_chatgpt.py
COPY --chown=65532:65532 deploy/litellm/validate_chatgpt_auth.py /app/validate_chatgpt_auth.py
USER 65532:65532

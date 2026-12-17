package agent

import (
	"os"
	"path/filepath"
	"testing"

	"artex.local/artex/internal/norma/llm"
)

func TestApplyGatewayPolicyForcesEndpointAndCredentialAndAllowsManagedModel(t *testing.T) {
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "gateway.key")
	if err := os.WriteFile(keyFile, []byte("sk-virtual-only\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Legacy direct-provider environment variables must never bypass LiteLLM.
	t.Setenv("ARTEX_LLM_PROVIDER", "anthropic")
	t.Setenv("ANTHROPIC_API_KEY", "upstream-secret-must-not-win")
	t.Setenv("ARTEX_LLM_BASE_URL", "https://bypass.invalid")
	t.Setenv("ARTEX_LLM_GATEWAY_URL", "http://llm-gateway:4000/v1/")
	configureGatewayModels(t, "artex-deepseek", "artex-codex")
	t.Setenv("ARTEX_LLM_GATEWAY_API_KEY_FILE", keyFile)
	t.Setenv("ARTEX_LLM_GATEWAY_API_KEY", "sk-must-not-win")
	t.Setenv("ARTEX_LLM_PSEUDONYMIZATION_ENABLED", "true")

	got, err := ApplyGatewayPolicy(Config{
		Format: llm.FormatAnthropic, BaseURL: "https://bypass.invalid", Model: "artex-codex", APIKey: "provider-secret", Proxy: "http://proxy.invalid", Stream: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Format != llm.FormatOpenAI || got.BaseURL != "http://llm-gateway:4000/v1" || got.Model != "artex-codex" || got.APIKey != "sk-virtual-only" || got.Proxy != "" {
		t.Fatalf("gateway policy not enforced: %+v", got)
	}
	if got.Stream {
		t.Fatal("pseudonymized gateway profile unexpectedly retained streaming")
	}
	t.Setenv("ARTEX_LLM_PSEUDONYMIZATION_ENABLED", "false")
	unshielded, err := ApplyGatewayPolicy(Config{Model: "artex-deepseek", Stream: true})
	if err != nil || !unshielded.Stream {
		t.Fatalf("disabled pseudonymization should preserve profile streaming: stream=%v err=%v", unshielded.Stream, err)
	}
	legacy, err := ApplyGatewayPolicy(Config{Model: "bypass"})
	if err != nil || legacy.Model != "artex-deepseek" {
		t.Fatalf("legacy model was not normalized to the default route: model=%q err=%v", legacy.Model, err)
	}
	if GatewayModelAllowed("bypass") {
		t.Fatal("unmanaged LiteLLM alias unexpectedly allowed for new input")
	}
}

func TestApplyGatewayPolicyRejectsUnsafeOrIncompleteConfiguration(t *testing.T) {
	configureGatewayModels(t, "artex-deepseek")
	t.Setenv("ARTEX_LLM_GATEWAY_API_KEY", "sk-test")
	for _, raw := range []string{"", "file:///tmp/socket", "http://user:pass@gateway:4000/v1"} {
		t.Setenv("ARTEX_LLM_GATEWAY_URL", raw)
		if _, err := ApplyGatewayPolicy(Config{}); err == nil {
			t.Fatalf("gateway URL %q unexpectedly accepted", raw)
		}
	}
}

package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func configureGatewayModels(t *testing.T, models ...string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gateway-models")
	if err := os.WriteFile(path, []byte(strings.Join(models, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARTEX_LLM_GATEWAY_MODELS_FILE", path)
}

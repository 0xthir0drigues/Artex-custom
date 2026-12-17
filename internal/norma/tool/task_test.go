package tool

import (
	"strings"
	"testing"
)

func TestSafeProcessEnvKeepsPythonRuntimeWithoutLeakingServerSecrets(t *testing.T) {
	t.Setenv("PYTHONPATH", "/opt/artex/python")
	t.Setenv("ARTEX_PG_DSN", "postgres://must-not-leak")
	t.Setenv("LITELLM_MASTER_KEY", "sk-must-not-leak")

	env := SafeProcessEnv(nil)
	joined := strings.Join(env, "\n")
	if !strings.Contains(joined, "PYTHONPATH=/opt/artex/python") {
		t.Fatalf("PYTHONPATH missing from safe process environment: %q", joined)
	}
	for _, secret := range []string{"ARTEX_PG_DSN=", "LITELLM_MASTER_KEY="} {
		if strings.Contains(joined, secret) {
			t.Fatalf("server secret %q leaked into safe process environment", secret)
		}
	}
}

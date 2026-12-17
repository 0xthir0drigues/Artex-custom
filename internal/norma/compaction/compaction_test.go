package compaction

import (
	"encoding/json"
	"fmt"
	"testing"

	"artex.local/artex/internal/norma/llm"
)

func toolRound(name string, index int) []llm.Message {
	id := fmt.Sprintf("call-%d", index)
	return []llm.Message{
		{Role: llm.RoleAssistant, Content: []llm.ContentBlock{{
			Type: llm.BlockToolUse, ID: id, Name: name, Input: json.RawMessage(`{}`),
		}}},
		{Role: llm.RoleUser, Content: []llm.ContentBlock{
			llm.ToolResultText(id, fmt.Sprintf("large-result-%d", index), false),
		}},
	}
}

func TestMicroCompactClearsStaleAgenticRunnerResults(t *testing.T) {
	for _, toolName := range []string{"BrowserRunner", "PentestRunner", "web_search", "TaskOutput"} {
		t.Run(toolName, func(t *testing.T) {
			var messages []llm.Message
			for i := 0; i < 8; i++ {
				messages = append(messages, toolRound(toolName, i)...)
			}
			compacted, changed := New(Config{}, nil).microCompact(messages)
			if !changed {
				t.Fatal("expected stale tool results to be compacted")
			}
			for i := 0; i < 8; i++ {
				result := compacted[i*2+1].Content[0]
				got := result.Content[0].Text
				if i < 3 && got != microClearedMessage {
					t.Fatalf("old result %d was retained: %q", i, got)
				}
				if i >= 3 && got == microClearedMessage {
					t.Fatalf("recent result %d was cleared", i)
				}
			}
		})
	}
}


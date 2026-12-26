package claudecompat

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go"
)

func body(t *testing.T, p anthropic.MessageNewParams) string {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestApplyHaiku55(t *testing.T) {
	p := anthropic.MessageNewParams{Model: "claude-haiku-5-5", MaxTokens: 512, Temperature: anthropic.Float(0.7)}
	Apply(&p)
	got := body(t, p)
	if strings.Contains(got, "temperature") {
		t.Errorf("temperature must be omitted: %s", got)
	}
	if !strings.Contains(got, `"thinking":{"type":"disabled"}`) {
		t.Errorf("thinking must be disabled: %s", got)
	}
}

func TestApplyKeepsCallerThinking(t *testing.T) {
	p := anthropic.MessageNewParams{Model: "claude-haiku-5-5", MaxTokens: 4096,
		Thinking: anthropic.ThinkingConfigParamUnion{OfAdaptive: &anthropic.ThinkingConfigAdaptiveParam{}}}
	Apply(&p)
	if got := body(t, p); !strings.Contains(got, `"adaptive"`) {
		t.Errorf("caller's thinking config was replaced: %s", got)
	}
}

func TestApplyLeavesOtherModelsAlone(t *testing.T) {
	p := anthropic.MessageNewParams{Model: "claude-haiku-4-5-20251001", MaxTokens: 512, Temperature: anthropic.Float(0)}
	before := body(t, p)
	Apply(&p)
	if got := body(t, p); got != before {
		t.Errorf("request changed:\n before %s\n after  %s", before, got)
	}
}

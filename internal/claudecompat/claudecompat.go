// Package claudecompat adapts Anthropic Messages requests to per-model rules,
// so the callers that build requests don't each need to know them.
package claudecompat

import (
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/packages/param"
)

// Apply adjusts params for its model. Call it last, just before sending.
//
// Claude Haiku 5.5 does not take sampling parameters, and it thinks by
// default, with thinking counted against max_tokens. aida's Haiku calls are
// short and latency-sensitive (the voice reply cap is 512 tokens), so
// thinking is turned off unless the caller configured it, which matches how
// Haiku 4.5 behaved here.
func Apply(params *anthropic.MessageNewParams) {
	if !strings.HasPrefix(string(params.Model), "claude-haiku-5-5") {
		return
	}
	params.Temperature = param.Opt[float64]{}
	params.TopP = param.Opt[float64]{}
	params.TopK = param.Opt[int64]{}
	if param.IsOmitted(params.Thinking) {
		disabled := anthropic.NewThinkingConfigDisabledParam()
		params.Thinking = anthropic.ThinkingConfigParamUnion{OfDisabled: &disabled}
	}
}

package gemini

import "github.com/gluonfield/jaz-harness/schema"

type usageCounters struct {
	prompt     int64
	tools      int64
	candidates int64
}

func (c *usageCounters) apply(u *schema.Usage, prompt, tools, cached, output, thoughts, total *int64) {
	u.SetReported(schema.UsageInput, &c.prompt, prompt)
	u.SetReported(schema.UsageInput, &c.tools, tools)
	u.InputTokens = c.prompt + c.tools
	u.SetReported(schema.UsageCacheRead, &u.CachedInputTokens, cached)
	u.SetReported(schema.UsageOutput, &c.candidates, output)
	u.SetReported(schema.UsageReasoning, &u.ReasoningTokens, thoughts)
	// Gemini reports thoughts separately. Billable output includes both counters.
	u.OutputTokens = c.candidates + u.ReasoningTokens
	u.SetReported(schema.UsageTotal, &u.TotalTokens, total)
	if u.Reported&schema.UsageTotal == 0 {
		u.TotalTokens = u.InputTokens + u.OutputTokens
	}
}

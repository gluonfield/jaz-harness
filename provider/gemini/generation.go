package gemini

import (
	"fmt"
	"strings"

	"github.com/gluonfield/jaz-harness/provider"
	"github.com/gluonfield/jaz-harness/schema"
)

// Both APIs share the generation policy but use different field names and level casing.
func generationConfig(req provider.Request, spec schema.ModelSpec, surface APISurface) (map[string]any, error) {
	level, err := mapGeminiThinkingLevel(spec, req.ReasoningEffort)
	if err != nil {
		return nil, err
	}
	cfg := map[string]any{}
	limitKey, topPKey := "maxOutputTokens", "topP"
	if surface == SurfaceInteractions {
		limitKey, topPKey = "max_output_tokens", "top_p"
		if level != "" {
			cfg["thinking_level"] = level
		}
	} else {
		thinking := map[string]any{"includeThoughts": true}
		if level != "" {
			thinking["thinkingLevel"] = strings.ToUpper(level)
		}
		cfg["thinkingConfig"] = thinking
	}
	if req.MaxOutputTokens > 0 {
		cfg[limitKey] = spec.OutputLimit(req.MaxOutputTokens)
	}
	if spec.Gemini != schema.Gemini4 {
		if req.Temperature != nil {
			cfg["temperature"] = *req.Temperature
		}
		if req.TopP != nil {
			cfg[topPKey] = *req.TopP
		}
	}
	return cfg, nil
}

func mapGeminiThinkingLevel(spec schema.ModelSpec, effort string) (string, error) {
	level := strings.ToLower(strings.TrimSpace(effort))
	// Earlier models use the original minimal/high aliases. Newer models
	// declare the ordered range accepted by both Gemini endpoints.
	minimum, maximum := "minimal", "high"
	if spec.Gemini == schema.Gemini4 {
		levels := spec.ReasoningEfforts
		minimum, maximum = levels[0], levels[len(levels)-1]
		if level == "xhigh" && maximum != level {
			return "", fmt.Errorf("gemini: model %q does not support xhigh", spec.ID)
		}
	}
	switch level {
	case "none", "minimal":
		return minimum, nil
	case "low", "medium", "high":
		return level, nil
	case "xhigh", "max":
		return maximum, nil
	default:
		return "", nil
	}
}

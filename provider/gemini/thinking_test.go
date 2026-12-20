package gemini

import (
	"strings"
	"testing"

	"github.com/gluonfield/jaz-harness/provider"
	"github.com/gluonfield/jaz-harness/schema"
)

// Vertex documents XHIGH for Gemini 4 Neon and Hydrogen only.
func TestThinkingLevelsMatchWhatEachModelSupports(t *testing.T) {
	for model, efforts := range map[string]string{
		"google/gemini-4-neon":     "low medium high xhigh",
		"google/gemini-4-hydrogen": "low medium high xhigh",
		"google/gemini-4-carbon":   "low medium high",
		"google/gemini-4-argon":    "low medium high",
	} {
		t.Run(model, func(t *testing.T) {
			if got := strings.Join(schema.LookupModel("vertex", model).ReasoningEfforts, " "); got != efforts {
				t.Errorf("offered efforts = %s, want %s", got, efforts)
			}
			client := New(Config{Mode: ModeAIStudio, APIKey: "key"})
			top := efforts[strings.LastIndex(efforts, " ")+1:]
			for asked, want := range map[string]string{"none": "low", "low": "low", "medium": "medium", "high": "high", "xhigh": "xhigh", "max": top} {
				request := provider.Request{Model: model, ReasoningEffort: asked}
				generate, genErr := client.buildRequestBody(request)
				interactions, intErr := client.buildInteractionsRequestBody(request)
				if asked == "xhigh" && top != "xhigh" {
					if genErr == nil || intErr == nil {
						t.Errorf("unsupported xhigh was accepted: generate %s, interactions %s", generate, interactions)
					}
					continue
				}
				if genErr != nil || intErr != nil {
					t.Fatalf("%s failed: generate %v, interactions %v", asked, genErr, intErr)
				}
				if !strings.Contains(string(generate), `"thinkingLevel":"`+strings.ToUpper(want)+`"`) ||
					!strings.Contains(string(interactions), `"thinking_level":"`+want+`"`) {
					t.Errorf("%s: want %s in generate %s and interactions %s", asked, want, generate, interactions)
				}
			}
		})
	}
}

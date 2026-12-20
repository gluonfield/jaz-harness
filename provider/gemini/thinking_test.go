package gemini

import (
	"strings"
	"testing"

	"github.com/gluonfield/jaz-harness/provider"
	"github.com/gluonfield/jaz-harness/schema"
)

func TestThinkingLevelsMatchWhatEachModelSupports(t *testing.T) {
	for model, efforts := range map[string]string{
		"google/gemini-helium":     "minimal low medium high xhigh",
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
			levels := strings.Fields(efforts)
			floor, top := levels[0], levels[len(levels)-1]
			for asked, want := range map[string]string{"none": floor, "minimal": floor, "low": "low", "medium": "medium", "high": "high", "xhigh": "xhigh", "max": top} {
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

func TestEarlierGeminiEffortAliases(t *testing.T) {
	for _, model := range []string{"gemini-2.5-flash", "google/gemini-3.5-flash-lite"} {
		for asked, want := range map[string]string{"none": "MINIMAL", "minimal": "MINIMAL", "xhigh": "HIGH", "max": "HIGH"} {
			body, err := New(Config{}).buildRequestBody(provider.Request{Model: model, ReasoningEffort: asked})
			if err != nil || !strings.Contains(string(body), `"thinkingLevel":"`+want+`"`) {
				t.Errorf("%s at %s: want %s, got %s (%v)", model, asked, want, body, err)
			}
		}
	}
}

func TestEarlierGeminiSamplingAndCache(t *testing.T) {
	client := New(Config{})
	temp, topP := 0.2, 0.8
	req := provider.Request{Model: "gemini-3.1-pro-preview", Temperature: &temp, TopP: &topP, CachedContentName: "cachedContents/example"}
	generate, err := client.buildRequestBody(req)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(generate), `"temperature":0.2`) || !strings.Contains(string(generate), `"topP":0.8`) ||
		!strings.Contains(string(generate), `"cachedContent":"cachedContents/example"`) {
		t.Errorf("missing sampling or cache controls: %s", generate)
	}
	interactions, err := client.buildInteractionsRequestBody(req)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(interactions), `"temperature":0.2`) || !strings.Contains(string(interactions), `"top_p":0.8`) {
		t.Errorf("missing sampling controls: %s", interactions)
	}
}

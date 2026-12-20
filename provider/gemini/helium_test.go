package gemini

import (
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gluonfield/jaz-harness/provider"
	"github.com/gluonfield/jaz-harness/schema"
)

func TestHeliumRequests(t *testing.T) {
	for _, surface := range []APISurface{SurfaceGenerateContent, SurfaceInteractions} {
		t.Run(string(surface), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					return
				}
				body := string(raw)
				for _, key := range []string{"cachedContent", "temperature", "topP", "top_p"} {
					if strings.Contains(body, `"`+key+`"`) {
						t.Errorf("unexpected %s in %s", key, body)
					}
				}
				if surface == SurfaceInteractions {
					if !strings.Contains(body, `"model":"gemini-helium"`) ||
						!strings.Contains(body, `"thinking_level":"minimal"`) || !strings.Contains(body, `"max_output_tokens":65536`) {
						t.Errorf("unexpected Interactions body: %s", body)
					}
					fmt.Fprint(w, "data: "+`{"event_type":"interaction.completed","interaction":{"id":"r","status":"completed","steps":[{"type":"model_output","content":[{"type":"text","text":"done"}]}],"usage":{"total_input_tokens":100,"total_cached_tokens":80,"total_output_tokens":3,"total_thought_tokens":7}}}`+"\n\n")
					return
				}
				if !strings.HasSuffix(r.URL.Path, "/models/gemini-helium:streamGenerateContent") ||
					!strings.Contains(body, `"thinkingLevel":"MINIMAL"`) || !strings.Contains(body, `"maxOutputTokens":65536`) {
					t.Errorf("unexpected GenerateContent request: %s %s", r.URL, body)
				}
				fmt.Fprint(w, "data: "+`{"candidates":[{"content":{"role":"model","parts":[{"text":"done"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":100,"cachedContentTokenCount":80,"candidatesTokenCount":3,"thoughtsTokenCount":7}}`+"\n\n")
			}))
			defer srv.Close()
			client := New(Config{Mode: ModeVertex, Surface: surface, BaseURL: srv.URL, RelayMode: true, APIKey: "key"})
			temp := 0.5
			req := provider.Request{
				Model: "google/gemini-helium", ReasoningEffort: "minimal", MaxOutputTokens: 70_000,
				Temperature: &temp, TopP: &temp, CachedContentName: "cachedContents/example",
				Messages: []schema.Message{
					{Role: schema.RoleUser, Blocks: []schema.ContentBlock{{Type: schema.BlockText, Text: "check"}}},
				},
			}
			res, err := client.Stream(t.Context(), req, nil)
			if err != nil {
				t.Fatal(err)
			}
			spec := schema.LookupModel(client.ID(), req.Model)
			want := (20*1.50 + 80*0.075 + (3+7)*7.50) / 1e6
			if got := spec.EstimateCostUSD(res.Usage); math.Abs(got-want) > 1e-12 {
				t.Errorf("cost = %g, want %g for %+v", got, want, res.Usage)
			}
		})
	}
}

func TestGeminiCumulativeOutputIncludesThinkingOnce(t *testing.T) {
	var usage schema.Usage
	var counters usageCounters
	prompt, output, thinking := int64(100), int64(5), int64(7)
	counters.apply(&usage, &prompt, nil, nil, nil, &thinking, nil)
	counters.apply(&usage, nil, nil, nil, &output, nil, nil)
	counters.apply(&usage, nil, nil, nil, &output, &thinking, nil)
	if usage.OutputTokens != 12 || usage.ReasoningTokens != 7 || usage.TotalTokens != 112 {
		t.Fatalf("unexpected cumulative usage: %+v", usage)
	}
}

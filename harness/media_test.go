package harness_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gluonfield/jaz-harness/harness"
	"github.com/gluonfield/jaz-harness/mcp"
	"github.com/gluonfield/jaz-harness/provider"
	"github.com/gluonfield/jaz-harness/provider/openai"
	"github.com/gluonfield/jaz-harness/schema"
	"github.com/gluonfield/jaz-harness/store"
	"github.com/gluonfield/jaz-harness/tools"
)

// One second of mono, 24 kHz PCM16 silence.
var sampleWAV = "UklGRqS7AABXQVZFZm10IBAAAAABAAEAwF0AAIC7AAACABAAZGF0YYC7AAAA" + strings.Repeat("A", 63996) + "AAA="

func mediaServer(t *testing.T, output string) (*httptest.Server, <-chan string) {
	t.Helper()
	compact, err := json.Marshal(json.RawMessage(output))
	if err != nil {
		t.Fatal(err)
	}
	requests := make(chan string, 3)
	var count atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		select {
		case requests <- string(raw):
		default:
			t.Error("unexpected extra media request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if count.Add(1) == 1 {
			writeEvents(w, `{"type":"response.completed","response":{"id":"r1","status":"completed","output":`+string(compact)+`}}`)
		} else {
			writeEvents(w, responseDone)
		}
	}))
	t.Cleanup(server.Close)
	return server, requests
}

func TestCodexAudioAcrossMCPRound(t *testing.T) {
	endpoint := mcp.NewServer("fixture", "1")
	endpoint.RegisterTool(mcp.Tool{Name: "listen", InputSchema: json.RawMessage(`{"type":"object"}`)}, func(context.Context, json.RawMessage) (mcp.CallToolResult, error) {
		return mcp.CallToolResult{Content: []mcp.ToolContent{
			{Type: "audio", MimeType: "audio/wav", Data: sampleWAV},
			{Type: "text", Text: "clip"},
		}}, nil
	})
	srv := httptest.NewServer(endpoint)
	defer srv.Close()
	client := mcp.NewHTTPClient("test", srv.URL, nil, srv.Client())
	defer client.Close()
	reg := tools.NewRegistry(nil, nil)
	if _, _, err := reg.RegisterMCPServer(t.Context(), client); err != nil {
		t.Fatal(err)
	}
	server, requests := mediaServer(t, `[{"type":"function_call","call_id":"c","name":"call_tool","arguments":"{\"name\":\"test_listen\",\"arguments\":{}}"}]`)
	ps := provider.NewRegistry()
	ps.Register("codex_oauth", openai.New(openai.Config{ProviderID: "codex_oauth", BaseURL: server.URL}))
	journal := store.NewMemoryStore()
	engine := harness.New(harness.Config{}, journal, ps, reg, nil, nil)
	th, err := engine.CreateThread(t.Context(), schema.Thread{Provider: "codex_oauth", Model: schema.OpenAIAstra63Model})
	if err != nil {
		t.Fatal(err)
	}
	out, err := engine.RunTurn(t.Context(), harness.TurnRequest{ThreadID: th.ID, Prompt: "Listen", Audio: []schema.AudioSource{
		{MediaType: "audio/wav", Base64: sampleWAV}, {FileID: "file-voice"},
	}})
	if err != nil || out.Steps != 2 {
		t.Fatalf("audio turn: %+v, %v", out, err)
	}
	first, second := <-requests, <-requests
	clip := `{"audio_url":"data:audio/wav;base64,` + sampleWAV + `","type":"input_audio"}`
	if !strings.Contains(first, clip+`,{"file_id":"file-voice","type":"input_audio"}`) || strings.Contains(first, "video_read") {
		t.Fatal(first)
	}
	if strings.Count(second, clip) != 2 || !strings.Contains(second, `"call_id":"c","output":[`+clip+`,{"text":"clip","type":"input_text"}]`) {
		t.Fatal(second)
	}
	events, err := journal.ListEventsAfter(t.Context(), th.ID, 0)
	raw, _ := json.Marshal(events)
	if err != nil || strings.Contains(string(raw), sampleWAV) || !strings.Contains(string(raw), `"audio_count":1`) {
		t.Fatalf("tool events: %s, %v", raw, err)
	}
}

type sampleReader struct{}

func (sampleReader) Metadata(context.Context) (harness.VideoMetadata, error) {
	return harness.VideoMetadata{DurationSeconds: 5, Width: 640, Height: 480, HasAudio: true, SourceFPS: 24}, nil
}

func (sampleReader) Read(_ context.Context, read harness.VideoRead) (harness.VideoMedia, error) {
	if read.StartSeconds != 1 || read.EndSeconds != 2 || read.Frames == nil || read.Frames.FPS != 1 || read.Frames.Crop == nil || read.Frames.Crop.X != 8 {
		return harness.VideoMedia{}, errors.New("private decoder error")
	}
	return harness.VideoMedia{
		Frames: []harness.VideoFrame{{TimestampSeconds: 1, ImageURL: "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="}},
		Audio:  &harness.VideoAudio{StartSeconds: 1, AudioURL: "data:audio/wav;base64," + sampleWAV},
	}, nil
}

func TestClientVideoRequestsAndOrderedReplay(t *testing.T) {
	server, requests := mediaServer(t, `[
        {"type":"video_metadata_call","execution":"client","id":"v1","video_id":"clip","call_id":"a"},
        {"type":"video_read_call","execution":"client","id":"v2","video_id":"clip","call_id":"b","status":"completed","compression":0.05,"start_seconds":1,"end_seconds":2,"modalities":["frames","audio"],"frames":{"fps":1,"crop":{"x":8,"y":0,"height":48,"width":64}}},
        {"type":"video_metadata_call","execution":"client","id":"v3","video_id":"unknown","call_id":"c"}
    ]`)
	journal := store.NewMemoryStore()
	engine, th := openAIHarness(t, journal, server, harness.Config{}, nil)
	out, err := engine.RunTurn(t.Context(), harness.TurnRequest{
		ThreadID: th.ID, Model: schema.OpenAIAstra63Model, Videos: []schema.VideoReference{{VideoID: "clip"}},
		VideoReaders: map[string]harness.VideoReader{"clip": sampleReader{}},
		HostedTools:  []schema.HostedTool{{Type: "video_read", Config: map[string]any{"execution": "client"}}},
	})
	if err != nil || out.Steps != 2 {
		t.Fatalf("video turn: %+v, %v", out, err)
	}
	first, second := <-requests, <-requests
	for _, req := range []string{first, second} {
		for _, want := range []string{`"type":"input_video_reference","video_id":"clip"`, `"execution":"client","type":"video_read"`, `"include":["reasoning.encrypted_content"]`, `"store":false`} {
			if !strings.Contains(req, want) {
				t.Fatalf("missing %s: %s", want, req)
			}
		}
	}
	var wire struct {
		Input []struct {
			Type        string
			CallID      string `json:"call_id"`
			Output      json.RawMessage
			Status      string
			Compression float64
		}
	}
	if err := json.Unmarshal([]byte(second), &wire); err != nil || len(wire.Input) != 7 {
		t.Fatalf("video replay %s, %v", second, err)
	}
	in := wire.Input
	if in[2].Compression != 0.05 || in[4].CallID != "a" || in[4].Type != "video_metadata_call_output" || !strings.Contains(string(in[4].Output), `"duration_seconds":5`) ||
		in[5].CallID != "b" || in[5].Type != "video_read_call_output" || in[5].Status != "completed" || !strings.Contains(string(in[5].Output), sampleWAV) || !strings.Contains(string(in[5].Output), `"timestamp_seconds":1`) ||
		in[6].CallID != "c" || string(in[6].Output) != `"video is unavailable"` {
		t.Fatal(second)
	}

	// Reusing authorized canonical history under a different credential must
	// never forward the previous credential's native reads or decoded clips.
	messages, err := journal.ListMessages(t.Context(), th.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	other := openai.New(openai.Config{BaseURL: server.URL, APIKey: "second-credential"})
	_, err = other.Stream(t.Context(), provider.Request{
		ThreadID: th.ID, Model: schema.OpenAIAstra63Model, Messages: messages,
		HostedTools: []schema.HostedTool{{Type: "video_read", Config: map[string]any{"execution": "client"}}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	replayed := <-requests
	if !strings.Contains(replayed, "input_video_reference") || strings.Contains(replayed, "video_read_call") ||
		strings.Contains(replayed, "video_metadata_call") || strings.Contains(replayed, sampleWAV) {
		t.Fatal("native video exchange escaped its replay scope")
	}
}

func TestHostedVideoAndPCMSurviveFollowUp(t *testing.T) {
	server, requests := mediaServer(t, `[
        {"type":"video_read_call","id":"vr","call_id":"vc","file_id":"file-video","execution":"server","status":"completed"},
        {"type":"video_read_call_output","id":"vo","call_id":"vc","execution":"server","status":"completed","output":"no audio"},
        {"type":"message","role":"assistant","content":[{"type":"output_text","text":"Done"}]}
    ]`)
	journal := store.NewMemoryStore()
	engine, th := openAIHarness(t, journal, server, harness.Config{}, nil)
	req := harness.TurnRequest{ThreadID: th.ID, Model: schema.OpenAIAstra63Model,
		Audio:       []schema.AudioSource{{MediaType: "audio/pcm", Base64: "AAA=", SampleRate: 16000}},
		Videos:      []schema.VideoReference{{FileID: "file-video"}},
		HostedTools: []schema.HostedTool{{Type: "video_read", Config: map[string]any{"execution": "server"}}},
	}
	out, err := engine.RunTurn(t.Context(), req)
	if err != nil || out.Steps != 1 || len(requests) != 1 {
		t.Fatalf("hosted video was not completed server-side: %+v %v", out, err)
	}
	msgs, err := journal.ListMessages(t.Context(), th.ID, 0)
	if err != nil || len(msgs) != 2 || len(msgs[1].Blocks) != 3 || msgs[1].Blocks[0].Type != schema.BlockHostedToolCall || msgs[1].Blocks[1].Type != schema.BlockHostedToolResult {
		t.Fatalf("missing hosted tool pair: %+v %v", msgs, err)
	}
	req.Videos = nil
	req.Audio = nil
	req.Prompt = "Again"
	if _, err := engine.RunTurn(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	first, second := <-requests, <-requests
	if !strings.Contains(first, `"execution":"server","file_id":"file-video","type":"input_video_reference"`) ||
		!strings.Contains(first, `"format":{"sample_rate":16000,"type":"audio/pcm"}`) ||
		!strings.Contains(second, `"type":"video_read_call_output"`) || strings.Contains(second, "function_call_output") {
		t.Fatalf("%s\n%s", first, second)
	}
}

func TestRejectInvalidMediaBeforeJournalOrRequest(t *testing.T) {
	server, requests := mediaServer(t, "[]")
	ps := provider.NewRegistry()
	for _, route := range []string{"openai", "codex_oauth"} {
		ps.Register(route, openai.New(openai.Config{ProviderID: route, BaseURL: server.URL}))
	}
	journal := store.NewMemoryStore()
	engine := harness.New(harness.Config{}, journal, ps, nil, nil, nil)
	th, err := engine.CreateThread(t.Context(), schema.Thread{Provider: "openai", Model: schema.OpenAIAstra63Model})
	if err != nil {
		t.Fatal(err)
	}
	empty, err := provider.FreezeToolManifest("no-video", nil, nil, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	hosted := []schema.HostedTool{{Type: "video_read", Config: map[string]any{"execution": "server"}}}
	client := []schema.HostedTool{{Type: "video_read", Config: map[string]any{"execution": "client"}}}
	video := []schema.VideoReference{{FileID: "file-video"}}
	for name, req := range map[string]harness.TurnRequest{
		"Codex video":          {Provider: "codex_oauth", Videos: video, HostedTools: hosted},
		"Codex PCM":            {Provider: "codex_oauth", Audio: []schema.AudioSource{{MediaType: "audio/pcm", Base64: "AAA=", SampleRate: 16000}}},
		"unsupported model":    {Model: "gpt-5.5", Audio: []schema.AudioSource{{FileID: "file-clip"}}},
		"ambiguous recording":  {Audio: []schema.AudioSource{{FileID: "file-clip", MediaType: "audio/wav", Base64: sampleWAV}}},
		"invalid base64":       {Audio: []schema.AudioSource{{MediaType: "audio/wav", Base64: "!!"}}},
		"invalid sample rate":  {Audio: []schema.AudioSource{{MediaType: "audio/pcm", Base64: "AAA=", SampleRate: 96000}}},
		"missing tool":         {Videos: video},
		"frozen manifest":      {Videos: video, HostedTools: hosted, Manifest: &empty},
		"mismatched execution": {Videos: video, HostedTools: client},
		"two execution modes":  {Videos: video, HostedTools: append(hosted, client...)},
		"missing reader":       {Videos: []schema.VideoReference{{VideoID: "clip"}}, HostedTools: client},
		"ambiguous video":      {Videos: []schema.VideoReference{{VideoID: "clip", FileID: "file-video"}}, HostedTools: hosted},
	} {
		t.Run(name, func(t *testing.T) {
			req.ThreadID = th.ID
			req.Prompt = "Keep this together"
			if _, err := engine.RunTurn(t.Context(), req); err == nil {
				t.Fatal("accepted unsupported media")
			}
			messages, err := journal.ListMessages(t.Context(), th.ID, 0)
			if err != nil || len(messages) != 0 || len(requests) != 0 {
				t.Fatalf("invalid turn reached history or network: %v, %d requests, %v", messages, len(requests), err)
			}
		})
	}
}

func TestClientVideoRejectsUnnegotiatedOrIncompleteCalls(t *testing.T) {
	for _, test := range []struct {
		name   string
		mode   string
		status string
	}{
		{"no video tool", "", "completed"},
		{"server tool only", "server", "completed"},
		{"partial call", "client", "incomplete"},
	} {
		t.Run(test.name, func(t *testing.T) {
			server, requests := mediaServer(t, `[{"type":"video_read_call","id":"v1","call_id":"vc","execution":"client","video_id":"clip","start_seconds":1,"end_seconds":2,"modalities":["audio"],"status":"`+test.status+`"}]`)
			engine, th := openAIHarness(t, store.NewMemoryStore(), server, harness.Config{}, nil)
			req := harness.TurnRequest{ThreadID: th.ID, Model: schema.OpenAIAstra63Model, Prompt: "Summarize"}
			if test.mode != "" {
				req.HostedTools = []schema.HostedTool{{Type: "video_read", Config: map[string]any{"execution": test.mode}}}
			}
			if test.mode == "client" {
				req.VideoReaders = map[string]harness.VideoReader{"clip": sampleReader{}}
				req.Videos = []schema.VideoReference{{VideoID: "clip"}}
			}
			if _, err := engine.RunTurn(t.Context(), req); err == nil || len(requests) != 1 {
				t.Fatalf("unexpected client video call accepted: %v, %d requests", err, len(requests))
			}
		})
	}
}

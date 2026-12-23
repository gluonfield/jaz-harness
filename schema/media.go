package schema

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// AudioSource contains one encoded recording or an existing provider file ID.
// Raw PCM is signed 16-bit little-endian mono and requires SampleRate.
type AudioSource struct {
	MediaType  string `json:"media_type,omitempty"`
	Base64     string `json:"base64,omitempty"`
	FileID     string `json:"file_id,omitempty"`
	SampleRate int    `json:"sample_rate,omitempty"`
}

// VideoReference selects a hosted file or a host-authorized client video.
type VideoReference struct {
	FileID  string `json:"file_id,omitempty"`
	VideoID string `json:"video_id,omitempty"`
}

// ClientVideo ties a native read or metadata result to its originating Responses call.
// Only the tool result carries Output. Keep the request immutable during execution.
type ClientVideo struct {
	Operation   VideoOperation  `json:"operation"`
	ReplayScope string          `json:"replay_scope"`
	Output      json.RawMessage `json:"output,omitempty"`
}

type VideoOperation string

const (
	VideoReadCall     VideoOperation = "video_read_call"
	VideoMetadataCall VideoOperation = "video_metadata_call"
)

func (v VideoReference) Execution() string {
	if v.FileID != "" {
		return "server"
	}
	return "client"
}

func (a AudioSource) Validate() error {
	if a.FileID != "" {
		if strings.TrimSpace(a.FileID) == "" || a.Base64 != "" || a.MediaType != "" || a.SampleRate != 0 {
			return errors.New("audio file ID must be supplied alone")
		}
		return nil
	}
	switch a.MediaType {
	case "audio/pcm":
		if a.SampleRate < 8000 || a.SampleRate > 48000 {
			return errors.New("PCM requires a sample rate of 8000–48000 Hz")
		}
	case "audio/wav", "audio/mpeg", "audio/mp4", "audio/webm", "audio/ogg":
		if a.SampleRate != 0 {
			return errors.New("sample rate applies only to PCM")
		}
	default:
		return fmt.Errorf("unsupported audio type %q", a.MediaType)
	}
	if strings.ContainsAny(a.Base64, "\r\n") {
		return errors.New("expected unwrapped base64 audio")
	}
	if len(a.Base64)+len(a.MediaType)+len("data:;base64,") > 50<<20 {
		return errors.New("audio data URL exceeds 50 MiB")
	}
	n, err := io.Copy(io.Discard, base64.NewDecoder(base64.StdEncoding, strings.NewReader(a.Base64)))
	if err != nil || n == 0 || (a.MediaType == "audio/pcm" && n%2 != 0) {
		return errors.New("invalid inline audio data")
	}
	return nil
}

// Media support depends on the exact model and route, including for gateways.
func (m ModelSpec) SupportsAudioInput() bool {
	return m.ID == OpenAIAstra63Model && (m.Provider == "openai" || m.Provider == "codex_oauth")
}

func (m ModelSpec) SupportsVideoRead() bool {
	return m.ID == OpenAIAstra63Model && m.Provider == "openai"
}

// ValidateMedia checks new input before journaling it and provider requests before transmission.
func (m ModelSpec) ValidateMedia(audio []AudioSource, videos []VideoReference) error {
	if len(audio) > 0 {
		if !m.SupportsAudioInput() {
			return fmt.Errorf("%s/%s does not support audio input", m.Provider, m.ID)
		}
		for _, a := range audio {
			if m.Provider == "codex_oauth" && a.MediaType == "audio/pcm" {
				return errors.New("Codex audio has no raw PCM format field")
			}
			if err := a.Validate(); err != nil {
				return err
			}
		}
	}
	for _, v := range videos {
		if !m.SupportsVideoRead() {
			return fmt.Errorf("%s/%s does not support video_read", m.Provider, m.ID)
		}
		if (v.FileID == "") == (v.VideoID == "") || strings.TrimSpace(v.FileID+v.VideoID) == "" {
			return errors.New("video requires exactly one file ID or client video ID")
		}
	}
	return nil
}

// VideoExecution checks the authorized tool declaration independently of user input.
func (m ModelSpec) VideoExecution(tools []HostedTool) (string, error) {
	var execution string
	for _, tool := range tools {
		if strings.TrimSpace(tool.Type) != "video_read" {
			continue
		}
		if !m.SupportsVideoRead() {
			return "", fmt.Errorf("%s/%s does not support video_read", m.Provider, m.ID)
		}
		mode, _ := tool.Config["execution"].(string)
		if execution != "" || len(tool.Config) != 1 || (mode != "server" && mode != "client") {
			return "", errors.New("video_read requires one server or client execution mode")
		}
		execution = mode
	}
	return execution, nil
}

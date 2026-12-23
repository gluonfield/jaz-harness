package harness

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/gluonfield/jaz-harness/provider"
	"github.com/gluonfield/jaz-harness/schema"
)

// VideoReader is bound by the host to one authorized recording for the turn.
// Implementations can receive parallel requests and must bound decoding work.
// Sample frames at the requested FPS, crop before resizing and exclude EndSeconds.
// For a silent video omit Audio when returning frames. Otherwise supply a WAV or
// M4A clip starting at StartSeconds and lasting at least 12.5 milliseconds.
type VideoReader interface {
	Metadata(context.Context) (VideoMetadata, error)
	Read(context.Context, VideoRead) (VideoMedia, error)
}

type VideoMetadata struct {
	DurationSeconds float64 `json:"duration_seconds"`
	Width           int     `json:"width"`
	Height          int     `json:"height"`
	SourceFPS       float64 `json:"source_fps,omitempty"`
	HasAudio        bool    `json:"has_audio"`
}

type VideoRead struct {
	StartSeconds float64      `json:"start_seconds"`
	EndSeconds   float64      `json:"end_seconds"`
	Modalities   []string     `json:"modalities"`
	Frames       *VideoFrames `json:"frames,omitempty"`
}

type VideoFrames struct {
	FPS  float64                            `json:"fps"`
	Size *struct{ Width, Height int }       `json:"size,omitempty"`
	Crop *struct{ X, Y, Width, Height int } `json:"crop,omitempty"`
}

type VideoMedia struct {
	Frames []VideoFrame `json:"frames,omitempty"`
	Audio  *VideoAudio  `json:"audio,omitempty"`
}

type VideoFrame struct {
	TimestampSeconds float64 `json:"timestamp_seconds"`
	ImageURL         string  `json:"image_url"`
}

type VideoAudio struct {
	StartSeconds float64 `json:"start_seconds"`
	AudioURL     string  `json:"audio_url"`
}

// Validate before committing any part of a mixed prompt. Explicit or resumed
// manifests take precedence over the caller's flat HostedTools list.
func (req TurnRequest) validateMedia(model schema.ModelSpec, prefix *provider.PromptPrefix) error {
	if err := model.ValidateMedia(req.Audio, req.Videos); err != nil {
		return err
	}
	if len(req.Videos) == 0 && len(req.VideoReaders) == 0 {
		return nil
	}
	hosted := (provider.Request{Prefix: prefix}).ResolvePrefix().HostedTools
	mode, err := model.VideoExecution(hosted)
	if err != nil {
		return err
	}
	if len(req.VideoReaders) > 0 && mode != "client" {
		return errors.New("video readers require client video_read")
	}
	for _, v := range req.Videos {
		if mode != v.Execution() {
			return errors.New("video reference requires a matching video_read tool")
		}
		if mode == "client" && req.VideoReaders[v.VideoID] == nil {
			return errors.New("client video reference requires an authorized reader")
		}
	}
	return nil
}

func readVideo(ctx context.Context, readers map[string]VideoReader, call schema.ContentBlock) (json.RawMessage, error) {
	var request struct {
		VideoID string `json:"video_id"`
		VideoRead
	}
	if json.Unmarshal(call.Arguments, &request) != nil || request.VideoID == "" || readers[request.VideoID] == nil {
		return nil, errors.New("video is unavailable")
	}
	reader := readers[request.VideoID]
	switch call.ClientVideo.Operation {
	case schema.VideoMetadataCall:
		metadata, err := reader.Metadata(ctx)
		if err != nil || metadata.DurationSeconds <= 0 || metadata.Width <= 0 || metadata.Height <= 0 {
			return nil, errors.New("video metadata is unavailable")
		}
		return json.Marshal(metadata)
	case schema.VideoReadCall:
		if !request.valid() {
			return nil, errors.New("invalid video interval or modalities")
		}
		media, err := reader.Read(ctx, request.VideoRead)
		if err != nil || !media.valid(request.VideoRead) {
			return nil, errors.New("video segment unavailable; try a shorter interval")
		}
		return json.Marshal(media)
	default:
		return nil, errors.New("unsupported video operation")
	}
}

func (r VideoRead) valid() bool {
	if r.StartSeconds < 0 || r.EndSeconds <= r.StartSeconds || len(r.Modalities) == 0 {
		return false
	}
	frames := slices.Contains(r.Modalities, "frames")
	audio := slices.Contains(r.Modalities, "audio")
	if len(r.Modalities) > 1 && (len(r.Modalities) != 2 || !frames || !audio) {
		return false
	}
	if !frames {
		return audio && r.Frames == nil
	}
	if r.Frames == nil || r.Frames.FPS <= 0 {
		return false
	}
	if size := r.Frames.Size; size != nil && (size.Width <= 0 || size.Height <= 0) {
		return false
	}
	if crop := r.Frames.Crop; crop != nil && (crop.X < 0 || crop.Y < 0 || crop.Width <= 0 || crop.Height <= 0) {
		return false
	}
	return true
}

func (m VideoMedia) valid(request VideoRead) bool {
	if (len(m.Frames) > 0) != slices.Contains(request.Modalities, "frames") {
		return false
	}
	if m.Audio != nil {
		if !slices.Contains(request.Modalities, "audio") || m.Audio.StartSeconds != request.StartSeconds {
			return false
		}
		header, data, _ := strings.Cut(m.Audio.AudioURL, ";base64,")
		if header != "data:audio/wav" && header != "data:audio/mp4" {
			return false
		}
		clip := schema.AudioSource{MediaType: strings.TrimPrefix(header, "data:"), Base64: data}
		if clip.Validate() != nil {
			return false
		}
	}
	for i, f := range m.Frames {
		if f.TimestampSeconds < request.StartSeconds || f.TimestampSeconds >= request.EndSeconds || (i > 0 && f.TimestampSeconds <= m.Frames[i-1].TimestampSeconds) {
			return false
		}
		if !validVideoFrame(f.ImageURL) {
			return false
		}
	}
	return len(m.Frames) > 0 || m.Audio != nil
}

func validVideoFrame(url string) bool {
	header, encoded, _ := strings.Cut(url, ",")
	if header != "data:image/jpeg;base64" && header != "data:image/png;base64" {
		return false
	}
	if len(encoded) > base64.StdEncoding.EncodedLen(50<<20) {
		return false
	}
	n, err := io.Copy(io.Discard, base64.NewDecoder(base64.StdEncoding, strings.NewReader(encoded)))
	return err == nil && n > 0 && n <= 50<<20
}

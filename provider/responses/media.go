package responses

import (
	"errors"

	"github.com/gluonfield/jaz-harness/schema"
)

func audioPart(a schema.AudioSource) map[string]any {
	part := map[string]any{"type": "input_audio"}
	if a.FileID != "" {
		part["file_id"] = a.FileID
	} else {
		part["audio_url"] = "data:" + a.MediaType + ";base64," + a.Base64
		if a.SampleRate != 0 {
			part["format"] = map[string]any{"type": "audio/pcm", "sample_rate": a.SampleRate}
		}
	}
	return part
}

func videoPart(v schema.VideoReference) map[string]any {
	part := map[string]any{"type": "input_video_reference", "execution": v.Execution()}
	if v.FileID != "" {
		part["file_id"] = v.FileID
	} else {
		part["video_id"] = v.VideoID
	}
	return part
}

func videoResult(b schema.ContentBlock) map[string]any {
	result := map[string]any{"type": string(b.ClientVideo.Operation) + "_output", "execution": "client", "call_id": b.CallID, "output": b.ClientVideo.Output}
	if b.ClientVideo.Operation == schema.VideoReadCall {
		result["status"] = "completed"
	}
	if b.IsError {
		result["output"] = b.Output
	}
	return result
}

func (item outputItem) clientVideoCall() bool {
	return (item.Type == "video_read_call" || item.Type == "video_metadata_call") && item.Execution == "client"
}

func (item outputItem) validateVideo(mode string) error {
	switch item.Type {
	case "video_metadata_call", "video_read_call", "video_metadata_call_output", "video_read_call_output":
		// Only hosted reads can omit execution.
		if item.Type == "video_read_call" && item.Execution == "" {
			item.Execution = "server"
		}
		if mode == "" || item.CallID == "" || item.Execution != mode {
			return errors.New("unexpected video operation in Responses stream")
		}
		if item.Type == "video_read_call" && mode == "client" && item.Status != "completed" {
			return errors.New("incomplete client video read")
		}
	}
	return nil
}

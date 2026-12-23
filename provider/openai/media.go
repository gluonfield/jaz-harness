package openai

import (
	"errors"

	"github.com/gluonfield/jaz-harness/schema"
)

// The host's frozen tool manifest remains authoritative, even on follow-up requests.
func (c *Client) validateMedia(model string, messages []schema.Message, tools []schema.HostedTool, compact bool) (string, error) {
	route := c.ID()
	if c.isCodexRoute() {
		route = "codex_oauth"
	}
	spec := schema.LookupModel(route, model)
	execution, err := spec.VideoExecution(tools)
	if err != nil {
		return "", err
	}
	for _, msg := range messages {
		for _, b := range msg.Blocks {
			if err := spec.ValidateMedia(b.Audio, b.Videos); err != nil {
				return "", err
			}
			if b.Type == schema.BlockAudio && (msg.Role != schema.RoleUser || len(b.Audio) == 0) {
				return "", errors.New("expected a user audio recording")
			}
			if b.Type == schema.BlockVideo && (msg.Role != schema.RoleUser || len(b.Videos) == 0) {
				return "", errors.New("expected a user video reference")
			}
			for _, v := range b.Videos {
				if !compact && execution != v.Execution() {
					return "", errors.New("input_video_reference requires a matching video_read tool")
				}
			}
			if b.VideoOperation != "" && (!spec.SupportsVideoRead() || (!compact && execution != "client")) {
				return "", errors.New("client video calls require client video_read")
			}
		}
	}
	return execution, nil
}

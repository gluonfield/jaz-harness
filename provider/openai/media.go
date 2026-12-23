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
			if err := validateMediaBlock(msg.Role, b); err != nil {
				return "", err
			}
			if err := spec.ValidateMedia(b.Audio, b.Videos); err != nil {
				return "", err
			}
			if b.ClientVideo != nil && (!spec.SupportsVideoRead() || (!compact && execution != "client")) {
				return "", errors.New("client video calls require client video_read")
			}
			for _, v := range b.Videos {
				if !compact && execution != v.Execution() {
					return "", errors.New("input_video_reference requires a matching video_read tool")
				}
			}
		}
	}
	return execution, nil
}

// Reject misplaced media instead of silently dropping it or encoding it under another role.
func validateMediaBlock(role schema.Role, b schema.ContentBlock) error {
	if b.ClientVideo != nil {
		operation := b.ClientVideo.Operation
		if operation != schema.VideoReadCall && operation != schema.VideoMetadataCall {
			return errors.New("unknown client video operation")
		}
		call := b.Type == schema.BlockToolCall && role == schema.RoleAssistant
		result := b.Type == schema.BlockToolResult && role == schema.RoleTool
		if !call && !result {
			return errors.New("client video requires an assistant call or tool result")
		}
	}
	if b.Type == schema.BlockAudio || len(b.Audio) > 0 {
		user := b.Type == schema.BlockAudio && role == schema.RoleUser
		tool := b.Type == schema.BlockToolResult && role == schema.RoleTool && b.ClientVideo == nil
		if (!user && !tool) || len(b.Audio) == 0 {
			return errors.New("audio requires a user recording or tool result")
		}
	}
	if b.Type == schema.BlockVideo || len(b.Videos) > 0 {
		if b.Type != schema.BlockVideo || role != schema.RoleUser || len(b.Videos) == 0 {
			return errors.New("expected a user video reference")
		}
	}
	return nil
}

package claude

import (
	"context"
	"encoding/json"
	"testing"
)

func TestConvertInteractionsResponseToClaudeNonStream_StringArgumentsAndFailures(t *testing.T) {
	t.Run("parses JSON string function_call arguments", func(t *testing.T) {
		raw := []byte(`{
			"id": "int_123",
			"model": "gemini-4-carbon",
			"status": "completed",
			"steps": [
				{
					"type": "function_call",
					"call_id": "call_abc",
					"name": "get_weather",
					"arguments": "{\"city\":\"Tokyo\",\"unit\":\"c\"}"
				}
			]
		}`)
		got := ConvertInteractionsResponseToClaudeNonStream(context.Background(), "claude-sonnet", nil, nil, raw, nil)
		var resp struct {
			Type       string `json:"type"`
			StopReason string `json:"stop_reason"`
			Content    []struct {
				Type  string         `json:"type"`
				ID    string         `json:"id"`
				Name  string         `json:"name"`
				Input map[string]any `json:"input"`
			} `json:"content"`
		}
		if err := json.Unmarshal(got, &resp); err != nil {
			t.Fatalf("unmarshal response: %v (raw=%s)", err, got)
		}
		if resp.Type != "message" || resp.StopReason != "tool_use" {
			t.Fatalf("unexpected message envelope: %+v", resp)
		}
		if len(resp.Content) != 1 || resp.Content[0].Input["city"] != "Tokyo" || resp.Content[0].Input["unit"] != "c" {
			t.Fatalf("expected parsed JSON object input, got %+v", resp.Content)
		}
	})

	t.Run("invalid JSON string arguments stay empty object", func(t *testing.T) {
		raw := []byte(`{
			"id": "int_124",
			"status": "completed",
			"steps": [{"type": "function_call", "name": "noop", "arguments": "not-json"}]
		}`)
		got := ConvertInteractionsResponseToClaudeNonStream(context.Background(), "claude-sonnet", nil, nil, raw, nil)
		var resp struct {
			Content []struct {
				Input map[string]any `json:"input"`
			} `json:"content"`
		}
		if err := json.Unmarshal(got, &resp); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if len(resp.Content) != 1 || len(resp.Content[0].Input) != 0 {
			t.Fatalf("expected empty object input for invalid JSON string, got %+v", resp.Content)
		}
	})

	t.Run("propagates failed interaction as Claude error envelope", func(t *testing.T) {
		raw := []byte(`{
			"interaction": {
				"id": "int_fail",
				"status": "failed",
				"error": {"code": "rate_limit_exceeded", "message": "quota exceeded"}
			}
		}`)
		got := ConvertInteractionsResponseToClaudeNonStream(context.Background(), "claude-sonnet", nil, nil, raw, nil)
		var resp struct {
			Type  string `json:"type"`
			Error struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(got, &resp); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if resp.Type != "error" || resp.Error.Type != "rate_limit_error" || resp.Error.Message != "quota exceeded" {
			t.Fatalf("unexpected error envelope: %+v", resp)
		}
	})

	t.Run("propagates cancelled interaction without explicit error node", func(t *testing.T) {
		raw := []byte(`{"id": "int_cancel", "status": "cancelled"}`)
		got := ConvertInteractionsResponseToClaudeNonStream(context.Background(), "claude-sonnet", nil, nil, raw, nil)
		var resp struct {
			Type  string `json:"type"`
			Error struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(got, &resp); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if resp.Type != "error" || resp.Error.Type != "api_error" || resp.Error.Message != "interaction cancelled" {
			t.Fatalf("unexpected cancelled error envelope: %+v", resp)
		}
	})
}

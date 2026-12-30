package builtin_test

import (
	"context"
	"testing"

	"github.com/MoeForge/moego/ojson"
	sdktranslator "github.com/gemmux/cpa-translator/sdk/translator"
	"github.com/gemmux/cpa-translator/sdk/translator/builtin"
)

func TestSetExternalPreviousResponseResolver(t *testing.T) {
	t.Cleanup(func() {
		builtin.SetExternalPreviousResponseResolver(nil)
	})

	builtin.SetExternalPreviousResponseResolver(func(id string) (string, bool) {
		switch id {
		case "resp_local_builtin_hook":
			return "  int_from_builtin_hook  ", true
		case "resp_local_builtin_invalid":
			return "  resp_local_should_reject  ", true
		default:
			return "", false
		}
	})

	reg := builtin.Registry()

	// Valid external resolution wires through to ConvertOpenAIResponsesRequestToInteractions.
	req := reg.TranslateRequestEnvelope(
		context.Background(),
		sdktranslator.FormatOpenAIResponse,
		sdktranslator.FormatInteractions,
		sdktranslator.RequestEnvelope{
			Format: sdktranslator.FormatOpenAIResponse,
			Model:  "gemini-2.5-pro",
			Body:   []byte(`{"model":"gemini-2.5-pro","previous_response_id":"resp_local_builtin_hook","input":[{"type":"function_call_output","call_id":"call_1","output":"ok"}]}`),
		},
	)
	if req.Err != nil {
		t.Fatalf("TranslateRequestEnvelope(valid) err = %v", req.Err)
	}
	if got := ojson.GetBytesNoCopy(req.Body, "previous_interaction_id").String(); got != "int_from_builtin_hook" {
		t.Fatalf("previous_interaction_id = %q, want %q. Body: %s", got, "int_from_builtin_hook", string(req.Body))
	}

	// Synthetic ID returned by the external resolver is rejected rather than forwarded.
	invalidReq := reg.TranslateRequestEnvelope(
		context.Background(),
		sdktranslator.FormatOpenAIResponse,
		sdktranslator.FormatInteractions,
		sdktranslator.RequestEnvelope{
			Format: sdktranslator.FormatOpenAIResponse,
			Model:  "gemini-2.5-pro",
			Body:   []byte(`{"model":"gemini-2.5-pro","previous_response_id":"resp_local_builtin_invalid","input":[{"type":"function_call_output","call_id":"call_1","output":"ok"}]}`),
		},
	)
	if invalidReq.Err == nil {
		t.Fatalf("TranslateRequestEnvelope(invalid synthetic return) err = nil, want 400 error. Body: %s", string(invalidReq.Body))
	}

	// Resetting with nil stops resolving the synthetic ID.
	builtin.SetExternalPreviousResponseResolver(nil)

	afterReset := reg.TranslateRequestEnvelope(
		context.Background(),
		sdktranslator.FormatOpenAIResponse,
		sdktranslator.FormatInteractions,
		sdktranslator.RequestEnvelope{
			Format: sdktranslator.FormatOpenAIResponse,
			Model:  "gemini-2.5-pro",
			Body:   []byte(`{"model":"gemini-2.5-pro","previous_response_id":"resp_local_builtin_hook","input":"follow up"}`),
		},
	)
	if afterReset.Err != nil {
		t.Fatalf("TranslateRequestEnvelope(after reset) err = %v", afterReset.Err)
	}
	if ojson.GetBytesNoCopy(afterReset.Body, "previous_interaction_id").Exists() {
		t.Fatalf("after nil reset, previous_interaction_id should be omitted. Body: %s", string(afterReset.Body))
	}
}

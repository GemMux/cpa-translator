package interactions

import (
	"context"
	"testing"

	"github.com/MoeForge/moego/ojson"
)

func TestConvertInteractionsResponseToGemini_FlushesPendingFunctionCallsOnCompletion(t *testing.T) {
	for _, completionEvent := range []string{"interaction.completed", "finish"} {
		t.Run(completionEvent, func(t *testing.T) {
			var state any
			ctx := context.Background()

			// Send multiple buffered function_call steps out of index order without step.stop.
			events := [][]byte{
				[]byte(`{"event_type":"interaction.created","interaction":{"id":"inter_1","model":"gemini-2.5-pro"}}`),
				[]byte(`{"event_type":"step.start","index":2,"step":{"type":"function_call","id":"call_2","name":"tool_two","arguments":{"k":2}}}`),
				[]byte(`{"event_type":"step.start","index":0,"step":{"type":"function_call","id":"call_0","name":"tool_zero","arguments":{"k":0}}}`),
				[]byte(`{"event_type":"step.start","index":1,"step":{"type":"function_call","id":"call_1","name":"tool_one","arguments":"{\"k\":1}"}}`),
			}
			for _, ev := range events {
				if chunks := ConvertInteractionsResponseToGemini(ctx, "gemini-2.5-pro", nil, nil, ev, &state); len(chunks) != 0 {
					t.Fatalf("unexpected chunk before completion for %s: %s", string(ev), string(chunks[0]))
				}
			}

			doneEvent := []byte(`{"event_type":"` + completionEvent + `","interaction":{"id":"inter_1","model":"gemini-2.5-pro","status":"completed"}}`)
			chunks := ConvertInteractionsResponseToGemini(ctx, "gemini-2.5-pro", nil, nil, doneEvent, &state)
			if len(chunks) != 1 {
				t.Fatalf("completion chunk count = %d, want 1", len(chunks))
			}

			parts := ojson.GetBytesNoCopy(chunks[0], "candidates.0.content.parts").Array()
			if len(parts) != 3 {
				t.Fatalf("parts count = %d, want 3; chunk=%s", len(parts), string(chunks[0]))
			}
			want := []struct {
				id   string
				name string
				k    int64
			}{
				{id: "call_0", name: "tool_zero", k: 0},
				{id: "call_1", name: "tool_one", k: 1},
				{id: "call_2", name: "tool_two", k: 2},
			}
			for i, w := range want {
				fc := parts[i].Get("functionCall")
				if got := fc.Get("id").String(); got != w.id {
					t.Fatalf("parts[%d].functionCall.id = %q, want %q", i, got, w.id)
				}
				if got := fc.Get("name").String(); got != w.name {
					t.Fatalf("parts[%d].functionCall.name = %q, want %q", i, got, w.name)
				}
				if got := fc.Get("args.k").Int(); got != w.k {
					t.Fatalf("parts[%d].functionCall.args.k = %d, want %d", i, got, w.k)
				}
			}
			if got := ojson.GetBytesNoCopy(chunks[0], "candidates.0.finishReason").String(); got != "STOP" {
				t.Fatalf("finishReason = %q, want STOP", got)
			}

			// A late step.stop after completion must not re-emit any function call.
			lateStop := []byte(`{"event_type":"step.stop","index":0}`)
			if lateChunks := ConvertInteractionsResponseToGemini(ctx, "gemini-2.5-pro", nil, nil, lateStop, &state); len(lateChunks) != 0 {
				t.Fatalf("late step.stop emitted unexpected chunks: %d", len(lateChunks))
			}
		})
	}
}

func TestConvertInteractionsResponseToGemini_NoDuplicateFunctionCallOnStepStopOrDelta(t *testing.T) {
	t.Run("step_stop_then_completed", func(t *testing.T) {
		var state any
		ctx := context.Background()

		startEv := []byte(`{"event_type":"step.start","index":0,"step":{"type":"function_call","id":"call_0","name":"lookup","arguments":{"q":"hello"}}}`)
		if chunks := ConvertInteractionsResponseToGemini(ctx, "gemini-2.5-pro", nil, nil, startEv, &state); len(chunks) != 0 {
			t.Fatalf("step.start should buffer function_call, got %d chunks", len(chunks))
		}

		stopEv := []byte(`{"event_type":"step.stop","index":0}`)
		stopChunks := ConvertInteractionsResponseToGemini(ctx, "gemini-2.5-pro", nil, nil, stopEv, &state)
		if len(stopChunks) != 1 {
			t.Fatalf("step.stop chunk count = %d, want 1", len(stopChunks))
		}
		if got := ojson.GetBytesNoCopy(stopChunks[0], "candidates.0.content.parts.0.functionCall.name").String(); got != "lookup" {
			t.Fatalf("step.stop functionCall.name = %q, want lookup", got)
		}

		doneEv := []byte(`{"event_type":"interaction.completed","interaction":{"id":"inter_1","model":"gemini-2.5-pro","status":"completed"}}`)
		doneChunks := ConvertInteractionsResponseToGemini(ctx, "gemini-2.5-pro", nil, nil, doneEv, &state)
		if len(doneChunks) != 1 {
			t.Fatalf("completion chunk count = %d, want 1", len(doneChunks))
		}
		if ojson.GetBytesNoCopy(doneChunks[0], "candidates.0.content.parts.0.functionCall").Exists() {
			t.Fatalf("completion chunk duplicated functionCall: %s", string(doneChunks[0]))
		}
	})

	t.Run("arguments_delta_overrides_buffered_stub_without_duplicate", func(t *testing.T) {
		var state any
		ctx := context.Background()

		startEv := []byte(`{"event_type":"step.start","index":0,"step":{"type":"function_call","id":"call_0","name":"lookup","arguments":{}}}`)
		if chunks := ConvertInteractionsResponseToGemini(ctx, "gemini-2.5-pro", nil, nil, startEv, &state); len(chunks) != 0 {
			t.Fatalf("step.start should buffer function_call, got %d chunks", len(chunks))
		}

		deltaEv := []byte(`{"event_type":"step.delta","index":0,"delta":{"type":"arguments_delta","arguments":"{\"q\":\"from_delta\"}"}}`)
		deltaChunks := ConvertInteractionsResponseToGemini(ctx, "gemini-2.5-pro", nil, nil, deltaEv, &state)
		if len(deltaChunks) != 1 {
			t.Fatalf("arguments_delta chunk count = %d, want 1", len(deltaChunks))
		}
		if got := ojson.GetBytesNoCopy(deltaChunks[0], "candidates.0.content.parts.0.functionCall.args.q").String(); got != "from_delta" {
			t.Fatalf("arguments_delta args.q = %q, want from_delta", got)
		}

		doneEv := []byte(`{"event_type":"interaction.completed","interaction":{"id":"inter_1","model":"gemini-2.5-pro","status":"completed"}}`)
		doneChunks := ConvertInteractionsResponseToGemini(ctx, "gemini-2.5-pro", nil, nil, doneEv, &state)
		if len(doneChunks) != 1 {
			t.Fatalf("completion chunk count = %d, want 1", len(doneChunks))
		}
		if ojson.GetBytesNoCopy(doneChunks[0], "candidates.0.content.parts.0.functionCall").Exists() {
			t.Fatalf("completion chunk duplicated functionCall after arguments_delta: %s", string(doneChunks[0]))
		}
	})
}

func TestSetGeminiUsageMetadataFromInteractionsUsageDoc_BridgedAndNative(t *testing.T) {
	tests := []struct {
		name               string
		usageJSON          string
		wantPrompt         int64
		wantCandidates     int64
		wantThoughts       int64
		wantTotal          int64
		wantHasThoughts    bool
		wantHasCandidates  bool
		wantHasTotal       bool
	}{
		{
			name:              "bridged_inclusive_output_with_total_tokens",
			usageJSON:         `{"input_tokens":100,"output_tokens":50,"reasoning_tokens":20,"total_tokens":150}`,
			wantPrompt:        100,
			wantCandidates:    30,
			wantThoughts:      20,
			wantTotal:         150,
			wantHasThoughts:   true,
			wantHasCandidates: true,
			wantHasTotal:      true,
		},
		{
			name:              "bridged_inclusive_output_without_total_tokens",
			usageJSON:         `{"input_tokens":100,"output_tokens":50,"reasoning_tokens":20}`,
			wantPrompt:        100,
			wantCandidates:    30,
			wantThoughts:      20,
			wantTotal:         150,
			wantHasThoughts:   true,
			wantHasCandidates: true,
			wantHasTotal:      true,
		},
		{
			name:              "bridged_reasoning_exceeds_output_clamped_at_zero",
			usageJSON:         `{"input_tokens":100,"output_tokens":10,"reasoning_tokens":20}`,
			wantPrompt:        100,
			wantCandidates:    0,
			wantThoughts:      20,
			wantTotal:         110,
			wantHasThoughts:   true,
			wantHasCandidates: true,
			wantHasTotal:      true,
		},
		{
			name:              "native_separate_output_and_thought_with_total_tokens",
			usageJSON:         `{"total_input_tokens":100,"total_output_tokens":30,"total_thought_tokens":20,"total_tokens":150}`,
			wantPrompt:        100,
			wantCandidates:    30,
			wantThoughts:      20,
			wantTotal:         150,
			wantHasThoughts:   true,
			wantHasCandidates: true,
			wantHasTotal:      true,
		},
		{
			name:              "native_separate_output_and_thought_without_total_tokens",
			usageJSON:         `{"total_input_tokens":100,"total_output_tokens":30,"total_thought_tokens":20}`,
			wantPrompt:        100,
			wantCandidates:    30,
			wantThoughts:      20,
			wantTotal:         150,
			wantHasThoughts:   true,
			wantHasCandidates: true,
			wantHasTotal:      true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rawNonStream := []byte(`{"id":"inter_u","model":"gemini-2.5-pro","steps":[{"type":"message","content":"hi"}],"usage":` + tc.usageJSON + `}`)
			nonStreamOut := ConvertInteractionsResponseToGeminiNonStream(context.Background(), "gemini-2.5-pro", nil, nil, rawNonStream, nil)

			var state any
			rawStream := []byte(`{"event_type":"interaction.completed","interaction":{"id":"inter_u","model":"gemini-2.5-pro","status":"completed","usage":` + tc.usageJSON + `}}`)
			streamChunks := ConvertInteractionsResponseToGemini(context.Background(), "gemini-2.5-pro", nil, nil, rawStream, &state)
			if len(streamChunks) != 1 {
				t.Fatalf("stream chunk count = %d, want 1", len(streamChunks))
			}

			for label, out := range map[string][]byte{"non_stream": nonStreamOut, "stream": streamChunks[0]} {
				if got := ojson.GetBytesNoCopy(out, "usageMetadata.promptTokenCount").Int(); got != tc.wantPrompt {
					t.Fatalf("%s promptTokenCount = %d, want %d; out=%s", label, got, tc.wantPrompt, string(out))
				}
				candNode := ojson.GetBytesNoCopy(out, "usageMetadata.candidatesTokenCount")
				if candNode.Exists() != tc.wantHasCandidates || candNode.Int() != tc.wantCandidates {
					t.Fatalf("%s candidatesTokenCount = (%v, %d), want (%v, %d); out=%s", label, candNode.Exists(), candNode.Int(), tc.wantHasCandidates, tc.wantCandidates, string(out))
				}
				thoughtNode := ojson.GetBytesNoCopy(out, "usageMetadata.thoughtsTokenCount")
				if thoughtNode.Exists() != tc.wantHasThoughts || thoughtNode.Int() != tc.wantThoughts {
					t.Fatalf("%s thoughtsTokenCount = (%v, %d), want (%v, %d); out=%s", label, thoughtNode.Exists(), thoughtNode.Int(), tc.wantHasThoughts, tc.wantThoughts, string(out))
				}
				totalNode := ojson.GetBytesNoCopy(out, "usageMetadata.totalTokenCount")
				if totalNode.Exists() != tc.wantHasTotal || totalNode.Int() != tc.wantTotal {
					t.Fatalf("%s totalTokenCount = (%v, %d), want (%v, %d); out=%s", label, totalNode.Exists(), totalNode.Int(), tc.wantHasTotal, tc.wantTotal, string(out))
				}
			}
		})
	}
}

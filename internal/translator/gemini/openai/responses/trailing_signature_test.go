package responses

import (
	"context"
	"strings"
	"testing"

	"github.com/MoeForge/moego/ojson"
	"github.com/google/uuid"
	"github.com/gemmux/cpa-translator/internal/cache"
	homekv "github.com/gemmux/cpa-translator/internal/home"
	sdktranslator "github.com/gemmux/cpa-translator/sdk/translator"
)

func TestGeminiResponsesLateSignaturePreservesSummary(t *testing.T) {
	chunks := []string{
		`data: {"candidates":[{"content":{"parts":[{"text":"Let me think.","thought":true}]}}],"responseId":"issue-5513"}`,
		`data: {"candidates":[{"content":{"parts":[{"text":"The answer is 42."}]}}]}`,
		`data: {"candidates":[{"content":{"parts":[{"text":"","thoughtSignature":"` + testResponsesGeminiThoughtSignature + `"}]},"finishReason":"STOP"}]}`,
		`data: [DONE]`,
	}
	var state any
	var completed ojson.Result
	for _, chunk := range chunks {
		for _, event := range ConvertGeminiResponseToOpenAIResponses(context.Background(), "gemini-3.8-flash-high", nil, nil, []byte(chunk), &state) {
			name, data := parseSSEEvent(t, event)
			if (name == "response.output_item.added" || name == "response.output_item.done") && data.Get("item.type").String() == "reasoning" && len(data.Get("item.summary").Array()) == 0 && data.Get("item.encrypted_content").String() != "" {
				t.Fatalf("late signature emitted an empty reasoning item: %s", data.Raw)
			}
			if name == "response.completed" {
				completed = data.Get("response.output")
			}
		}
	}
	if len(completed.Array()) != 2 || completed.Get("0.summary.0.text").String() != "Let me think." || completed.Get("1.type").String() != "message" {
		t.Fatalf("unexpected completed output: %s", completed.Raw)
	}
	replayed, _ := ConvertOpenAIResponsesRequestToGemini("gemini-3.8-flash-high", []byte(`{"input":`+completed.Raw+`}`), false)
	if ojson.GetBytesNoCopy(replayed, "contents.0.parts.1.thoughtSignature").String() != testResponsesGeminiThoughtSignature {
		t.Fatalf("late text signature was not restored: %s", replayed)
	}
}

func TestGeminiResponsesCachedTextSignatureReplayBoundaries(t *testing.T) {
	const model = "gemini-3.8-flash-high"
	const messageID = "msg_resp_issue-5513-boundaries_0"
	const text = "An exact signed answer."
	if !cacheGeminiResponsesTextSignatures(context.Background(), model, messageID, text, []string{testResponsesGeminiThoughtSignature}) {
		t.Fatal("could not seed text signature replay cache")
	}
	message := `{"id":"` + messageID + `","type":"message","role":"assistant","content":[{"type":"output_text","text":"` + text + `"}]}`
	for _, testCase := range []struct {
		name          string
		model         string
		message       string
		wantSignature bool
	}{
		{name: "exact", model: model, message: message, wantSignature: true},
		{name: "different model", model: "gemini-other", message: message},
		{name: "edited text", model: model, message: strings.ReplaceAll(message, text, "Edited answer.")},
		{name: "different ID", model: model, message: strings.ReplaceAll(message, messageID, messageID+"-other")},
		{name: "no ID", model: model, message: strings.ReplaceAll(message, `"id":"`+messageID+`",`, "")},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			request := []byte(`{"input":[` + testCase.message + `]}`)
			output, _ := ConvertOpenAIResponsesRequestToGemini(testCase.model, request, false)
			got := strings.Contains(string(output), testResponsesGeminiThoughtSignature)
			if got != testCase.wantSignature {
				t.Fatalf("signature restored=%v, want %v: %s", got, testCase.wantSignature, output)
			}
		})
	}
	carrier := []byte(`{"type":"reasoning","summary":[]}`)
	carrier, _ = ojson.SetBytes(carrier, "encrypted_content", encodeGeminiResponsesCarrier(testResponsesGeminiThoughtSignature, geminiResponsesCarrierPrevious, geminiResponsesCarrierText))
	request := []byte(`{"input":[` + message + `,` + string(carrier) + `]}`)
	output, _ := ConvertOpenAIResponsesRequestToGemini(model, request, false)
	if strings.Count(string(output), testResponsesGeminiThoughtSignature) != 1 {
		t.Fatalf("explicit carrier duplicated cached signature: %s", output)
	}
}

func TestGeminiResponsesTextSignatureCacheRejectsInvalidSignature(t *testing.T) {
	if cacheGeminiResponsesTextSignatures(context.Background(), "gemini-test", "msg_resp_invalid_0", "answer", []string{"invalid"}) {
		t.Fatal("invalid signature was accepted into replay cache")
	}
	var state any
	line := []byte(`data: {"candidates":[{"content":{"parts":[{"text":"answer"},{"text":"","thoughtSignature":"invalid"}]},"finishReason":"STOP"}],"responseId":"invalid-cache-fallback"}`)
	var completed ojson.Result
	streamEvents := ConvertGeminiResponseToOpenAIResponses(context.Background(), "gemini-test", nil, nil, line, &state)
	streamEvents = append(streamEvents, ConvertGeminiResponseToOpenAIResponses(context.Background(), "gemini-test", nil, nil, []byte("[DONE]"), &state)...)
	for _, chunk := range streamEvents {
		name, data := parseSSEEvent(t, chunk)
		if name == "response.completed" {
			completed = data.Get("response.output")
		}
	}
	if len(completed.Array()) != 2 || completed.Get("1.type").String() != "reasoning" {
		t.Fatalf("uncacheable signature lost its fallback carrier: %s", completed.Raw)
	}
}

func TestGeminiResponsesLateSignatureReplayWithThinkingSuffix(t *testing.T) {
	var state any
	line := []byte(`data: {"candidates":[{"content":{"parts":[{"text":"suffix answer"},{"text":"","thoughtSignature":"` + testResponsesGeminiThoughtSignature + `"}]},"finishReason":"STOP"}],"responseId":"issue-5513-suffix"}`)
	var completed ojson.Result
	streamEvents := ConvertGeminiResponseToOpenAIResponses(context.Background(), "gemini-2.5-pro(8192)", nil, nil, line, &state)
	streamEvents = append(streamEvents, ConvertGeminiResponseToOpenAIResponses(context.Background(), "gemini-2.5-pro(8192)", nil, nil, []byte("[DONE]"), &state)...)
	for _, chunk := range streamEvents {
		name, data := parseSSEEvent(t, chunk)
		if name == "response.completed" {
			completed = data.Get("response.output")
		}
	}
	output, _ := ConvertOpenAIResponsesRequestToGemini("gemini-2.5-pro", []byte(`{"input":`+completed.Raw+`}`), false)
	if ojson.GetBytesNoCopy(output, "contents.0.parts.0.thoughtSignature").String() != testResponsesGeminiThoughtSignature {
		t.Fatalf("executor base model could not restore suffixed response signature: %s", output)
	}
}

func TestGeminiResponsesCachedSignaturesMergeExplicitPrefixInOrder(t *testing.T) {
	const model = "gemini-3.8-flash-high"
	const messageID = "msg_resp_issue-5513-merge_0"
	signature2 := differentResponsesGeminiThoughtSignature(t)
	if !cacheGeminiResponsesTextSignatures(context.Background(), model, messageID, "answer", []string{testResponsesGeminiThoughtSignature, signature2}) {
		t.Fatal("could not seed replay cache")
	}
	for _, explicitSignature := range []string{testResponsesGeminiThoughtSignature, signature2} {
		carrier := []byte(`{"type":"reasoning","summary":[]}`)
		carrier, _ = ojson.SetBytes(carrier, "encrypted_content", encodeGeminiResponsesCarrier(explicitSignature, geminiResponsesCarrierPrevious, geminiResponsesCarrierText))
		request := []byte(`{"input":[{"id":"` + messageID + `","type":"message","role":"assistant","content":[{"type":"output_text","text":"answer"}]},` + string(carrier) + `]}`)
		output, _ := ConvertOpenAIResponsesRequestToGemini(model, request, false)
		parts := ojson.GetBytesNoCopy(output, "contents.0.parts").Array()
		if len(parts) != 2 || parts[0].Get("text").String() != "answer" || parts[0].Get("thoughtSignature").String() != testResponsesGeminiThoughtSignature || parts[1].Get("thoughtSignature").String() != signature2 {
			t.Fatalf("partial explicit carrier changed cached signature order: %s", output)
		}
	}
}

func TestGeminiResponsesLateThoughtSignatureDoesNotBindEarlierMessage(t *testing.T) {
	signature2 := differentResponsesGeminiThoughtSignature(t)
	lines := []string{
		`data: {"candidates":[{"content":{"parts":[{"text":"earlier answer"}]}}],"responseId":"issue-5513-thought-boundary"}`,
		`data: {"candidates":[{"content":{"parts":[{"text":"later thought","thought":true,"thoughtSignature":"` + testResponsesGeminiThoughtSignature + `"}]}}]}`,
		`data: {"candidates":[{"content":{"parts":[{"text":"","thoughtSignature":"` + signature2 + `"}]},"finishReason":"STOP"}]}`,
		`data: [DONE]`,
	}
	var state any
	var completed ojson.Result
	for _, line := range lines {
		for _, chunk := range ConvertGeminiResponseToOpenAIResponses(context.Background(), "gemini-3.8-flash-high", nil, nil, []byte(line), &state) {
			name, data := parseSSEEvent(t, chunk)
			if name == "response.completed" {
				completed = data.Get("response.output")
			}
		}
	}
	output, _ := ConvertOpenAIResponsesRequestToGemini("gemini-3.8-flash-high", []byte(`{"input":`+completed.Raw+`}`), false)
	parts := ojson.GetBytesNoCopy(output, "contents.0.parts").Array()
	if len(parts) < 2 || parts[0].Get("thoughtSignature").String() != "" || parts[1].Get("thoughtSignature").String() != testResponsesGeminiThoughtSignature || !strings.Contains(string(output), signature2) {
		t.Fatalf("late thought signature rebound to the earlier message: %s", output)
	}
}

func TestGeminiResponsesCacheRecoveryPreservesFallbackSignatureOrder(t *testing.T) {
	previousHome := homekv.Current()
	t.Cleanup(func() { homekv.SetCurrent(previousHome) })
	signature2 := differentResponsesGeminiThoughtSignature(t)
	lines := []string{
		`data: {"candidates":[{"content":{"parts":[{"text":"recovery answer"}]}}],"responseId":"issue-5513-cache-recovery"}`,
		`data: {"candidates":[{"content":{"parts":[{"text":"","thoughtSignature":"` + testResponsesGeminiThoughtSignature + `"}]}}]}`,
		`data: {"candidates":[{"content":{"parts":[{"text":"","thoughtSignature":"` + signature2 + `"}]},"finishReason":"STOP"}]}`,
		`data: [DONE]`,
	}
	var state any
	var completed ojson.Result
	for index, line := range lines {
		// A disabled Home client rejects the first cache write. Returning to
		// local storage makes the next write succeed without timers or mocks.
		if index == 1 {
			homekv.SetCurrent(&homekv.Client{})
		} else {
			homekv.SetCurrent(nil)
		}
		for _, chunk := range ConvertGeminiResponseToOpenAIResponses(context.Background(), "gemini-3.8-flash-high", nil, nil, []byte(line), &state) {
			name, data := parseSSEEvent(t, chunk)
			if name == "response.completed" {
				completed = data.Get("response.output")
			}
		}
	}
	if len(completed.Array()) != 2 || decodedResponsesCarrierSignature(t, completed.Get("1.encrypted_content").String()) != testResponsesGeminiThoughtSignature {
		t.Fatalf("expected only the first write's fallback carrier: %s", completed.Raw)
	}
	output, _ := ConvertOpenAIResponsesRequestToGemini("gemini-3.8-flash-high", []byte(`{"input":`+completed.Raw+`}`), false)
	parts := ojson.GetBytesNoCopy(output, "contents.0.parts").Array()
	if len(parts) != 2 || parts[0].Get("thoughtSignature").String() != testResponsesGeminiThoughtSignature || parts[1].Get("thoughtSignature").String() != signature2 {
		t.Fatalf("cache recovery changed fallback signature order: %s", output)
	}
}

func TestGeminiResponsesTrailingSignatureTenantIsolation(t *testing.T) {
	cache.ClearAntigravityReasoningReplayCache()
	t.Cleanup(cache.ClearAntigravityReasoningReplayCache)

	const model = "gemini-3.8-flash-high"
	sigA := testResponsesGeminiThoughtSignature
	sigB := differentResponsesGeminiThoughtSignature(t)

	ctxTenantA := cache.WithSignatureCacheScope(context.Background(), "tenant-a-cred")
	ctxTenantB := cache.WithSignatureCacheScope(context.Background(), "tenant-b-cred")

	// Both tenants receive identical responseId, visible text, and message ID,
	// but different thought signatures under their respective credential scopes.
	runStream := func(ctx context.Context, sig string) ojson.Result {
		chunks := []string{
			`data: {"candidates":[{"content":{"parts":[{"text":"Shared assistant answer."}]}}],"responseId":"shared-resp-id"}`,
			`data: {"candidates":[{"content":{"parts":[{"text":"","thoughtSignature":"` + sig + `"}]},"finishReason":"STOP"}]}`,
			`data: [DONE]`,
		}
		var state any
		var completed ojson.Result
		for _, chunk := range chunks {
			for _, event := range ConvertGeminiResponseToOpenAIResponses(ctx, model, nil, nil, []byte(chunk), &state) {
				name, data := parseSSEEvent(t, event)
				if name == "response.completed" {
					completed = data.Get("response.output")
				}
			}
		}
		return completed
	}

	completedA := runStream(ctxTenantA, sigA)
	completedB := runStream(ctxTenantB, sigB)
	if completedA.Get("0.id").String() != completedB.Get("0.id").String() {
		t.Fatalf("expected identical message IDs for isolation test: A=%q B=%q", completedA.Get("0.id").String(), completedB.Get("0.id").String())
	}

	reqBody := []byte(`{"input":` + completedA.Raw + `}`)

	// Tenant A restores only Tenant A's signature via TranslateRequestEnvelope.
	envA := sdktranslator.TranslateRequestEnvelope(ctxTenantA, sdktranslator.FormatOpenAIResponse, sdktranslator.FormatGemini, sdktranslator.RequestEnvelope{
		Format: sdktranslator.FormatOpenAIResponse,
		Model:  model,
		Body:   reqBody,
	})
	if envA.Err != nil {
		t.Fatalf("TranslateRequestEnvelope(tenantA) error: %v", envA.Err)
	}
	if got := ojson.GetBytesNoCopy(envA.Body, "contents.0.parts.0.thoughtSignature").String(); got != sigA {
		t.Fatalf("tenant A restored signature = %q, want %q", got, sigA)
	}

	// Tenant B restores only Tenant B's signature.
	envB := sdktranslator.TranslateRequestEnvelope(ctxTenantB, sdktranslator.FormatOpenAIResponse, sdktranslator.FormatGemini, sdktranslator.RequestEnvelope{
		Format: sdktranslator.FormatOpenAIResponse,
		Model:  model,
		Body:   reqBody,
	})
	if envB.Err != nil {
		t.Fatalf("TranslateRequestEnvelope(tenantB) error: %v", envB.Err)
	}
	if got := ojson.GetBytesNoCopy(envB.Body, "contents.0.parts.0.thoughtSignature").String(); got != sigB {
		t.Fatalf("tenant B restored signature = %q, want %q", got, sigB)
	}

	// A third tenant C and an unscoped caller must not read either tenant's signature.
	ctxTenantC := cache.WithSignatureCacheScope(context.Background(), "tenant-c-cred")
	outC, errC := ConvertOpenAIResponsesRequestToGeminiWithContext(ctxTenantC, model, reqBody, false)
	if errC != nil {
		t.Fatalf("ConvertOpenAIResponsesRequestToGeminiWithContext(tenantC) error: %v", errC)
	}
	if strings.Contains(string(outC), sigA) || strings.Contains(string(outC), sigB) {
		t.Fatalf("tenant C leaked another tenant's signature: %s", outC)
	}

	outUnscoped, errUnscoped := ConvertOpenAIResponsesRequestToGemini(model, reqBody, false)
	if errUnscoped != nil {
		t.Fatalf("ConvertOpenAIResponsesRequestToGemini(unscoped) error: %v", errUnscoped)
	}
	if strings.Contains(string(outUnscoped), sigA) || strings.Contains(string(outUnscoped), sigB) {
		t.Fatalf("unscoped caller leaked a scoped tenant's signature: %s", outUnscoped)
	}
}

func TestGeminiResponsesTrailingSignatureRequireScopeRefusesUnscopedCache(t *testing.T) {
	cache.ClearAntigravityReasoningReplayCache()
	t.Cleanup(cache.ClearAntigravityReasoningReplayCache)

	const model = "gemini-3.8-flash-high"
	reqScopeCtx := cache.RequireSignatureCacheScope(context.Background())

	// Seeding unscoped cache should not be readable under RequireSignatureCacheScope.
	if !cacheGeminiResponsesTextSignatures(context.Background(), model, "msg_resp_reqscope_0", "Unscoped text", []string{testResponsesGeminiThoughtSignature}) {
		t.Fatal("failed to seed unscoped cache")
	}
	reqBody := []byte(`{"input":[{"id":"msg_resp_reqscope_0","type":"message","role":"assistant","content":[{"type":"output_text","text":"Unscoped text"}]}]}`)
	out, err := ConvertOpenAIResponsesRequestToGeminiWithContext(reqScopeCtx, model, reqBody, false)
	if err != nil {
		t.Fatalf("ConvertOpenAIResponsesRequestToGeminiWithContext error: %v", err)
	}
	if strings.Contains(string(out), testResponsesGeminiThoughtSignature) {
		t.Fatalf("RequireSignatureCacheScope read unscoped cache entry: %s", out)
	}

	// Writing under RequireSignatureCacheScope must fail cache write and emit fallback carrier.
	var state any
	var completed ojson.Result
	line := []byte(`data: {"candidates":[{"content":{"parts":[{"text":"Scoped answer"},{"text":"","thoughtSignature":"` + testResponsesGeminiThoughtSignature + `"}]},"finishReason":"STOP"}],"responseId":"req-scope-write"}`)
	events := ConvertGeminiResponseToOpenAIResponses(reqScopeCtx, model, nil, nil, line, &state)
	events = append(events, ConvertGeminiResponseToOpenAIResponses(reqScopeCtx, model, nil, nil, []byte("[DONE]"), &state)...)
	for _, ev := range events {
		name, data := parseSSEEvent(t, ev)
		if name == "response.completed" {
			completed = data.Get("response.output")
		}
	}
	if len(completed.Array()) != 2 || completed.Get("1.type").String() != "reasoning" {
		t.Fatalf("expected fallback reasoning carrier when scope is required but empty: %s", completed.Raw)
	}
}

func TestGeminiResponsesFallbackResponseIDUsesCSPRNGUUID(t *testing.T) {
	seen := make(map[string]bool)
	assertValidUUIDResponseID := func(t *testing.T, id string) {
		t.Helper()
		if !strings.HasPrefix(id, "resp_") {
			t.Fatalf("fallback response ID %q missing resp_ prefix", id)
		}
		rawUUID := strings.TrimPrefix(id, "resp_")
		parsed, err := uuid.Parse(rawUUID)
		if err != nil {
			t.Fatalf("fallback response ID %q is not a valid UUID: %v", id, err)
		}
		if parsed.Version() != 4 {
			t.Fatalf("fallback response ID %q UUID version = %d, want 4 (CSPRNG)", id, parsed.Version())
		}
		if seen[id] {
			t.Fatalf("duplicate fallback response ID generated: %q", id)
		}
		seen[id] = true
	}

	// Streaming fallback IDs (no responseId in Gemini payload).
	for i := 0; i < 16; i++ {
		var state any
		events := ConvertGeminiResponseToOpenAIResponses(
			context.Background(),
			"gemini-2.5-flash",
			nil,
			nil,
			[]byte(`data: {"candidates":[{"content":{"parts":[{"text":"hello"}]},"finishReason":"STOP"}]}`),
			&state,
		)
		if len(events) == 0 {
			t.Fatal("expected streaming events")
		}
		_, data := parseSSEEvent(t, events[0])
		assertValidUUIDResponseID(t, data.Get("response.id").String())
	}

	// Non-streaming fallback IDs (no responseId in Gemini payload).
	for i := 0; i < 16; i++ {
		out := ConvertGeminiResponseToOpenAIResponsesNonStream(
			context.Background(),
			"gemini-2.5-flash",
			nil,
			nil,
			[]byte(`{"candidates":[{"content":{"parts":[{"text":"hello"}]},"finishReason":"STOP"}]}`),
			nil,
		)
		assertValidUUIDResponseID(t, ojson.GetBytesNoCopy(out, "id").String())
	}
}

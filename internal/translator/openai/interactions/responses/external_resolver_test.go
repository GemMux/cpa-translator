package responses

import (
	"errors"
	"sync"
	"testing"

	"github.com/MoeForge/moego/ojson"
)

func TestExternalPreviousResponseResolver_ValidAndTrimmed(t *testing.T) {
	t.Cleanup(func() { SetExternalPreviousResponseResolver(nil) })

	var received []string
	SetExternalPreviousResponseResolver(func(id string) (string, bool) {
		received = append(received, id)
		switch id {
		case "resp_local_ext_valid":
			return "int_upstream_valid", true
		case "resp_local_ext_padded":
			return "  \t int_upstream_trimmed \n ", true
		case "int_non_synthetic":
			return "  int_remapped_upstream  ", true
		default:
			return "", false
		}
	})

	if got, ok := ResolvePreviousResponseID("resp_local_ext_valid"); !ok || got != "int_upstream_valid" {
		t.Fatalf("ResolvePreviousResponseID(valid) = (%q, %v), want (%q, true)", got, ok, "int_upstream_valid")
	}
	if got, ok := ResolvePreviousResponseID("  resp_local_ext_padded  "); !ok || got != "int_upstream_trimmed" {
		t.Fatalf("ResolvePreviousResponseID(padded) = (%q, %v), want (%q, true)", got, ok, "int_upstream_trimmed")
	}
	if got, ok := ResolvePreviousResponseID("int_non_synthetic"); !ok || got != "int_remapped_upstream" {
		t.Fatalf("ResolvePreviousResponseID(non-synthetic) = (%q, %v), want (%q, true)", got, ok, "int_remapped_upstream")
	}
	if got, ok := ResolvePreviousResponseID("   "); ok || got != "" {
		t.Fatalf("ResolvePreviousResponseID(blank) = (%q, %v), want (\"\", false)", got, ok)
	}

	wantReceived := []string{"resp_local_ext_valid", "resp_local_ext_padded", "int_non_synthetic"}
	if len(received) != len(wantReceived) {
		t.Fatalf("resolver received %v, want %v", received, wantReceived)
	}
	for i := range wantReceived {
		if received[i] != wantReceived[i] {
			t.Fatalf("resolver received[%d] = %q, want %q", i, received[i], wantReceived[i])
		}
	}
}

func TestExternalPreviousResponseResolver_WhitespaceOnlyFallback(t *testing.T) {
	t.Cleanup(func() { SetExternalPreviousResponseResolver(nil) })

	const localWithLRU = "resp_local_ext_ws_lru"
	const localWithoutLRU = "resp_local_ext_ws_unmapped"
	recordSyntheticResponsesUpstreamID(localWithLRU, "int_from_local_lru")
	t.Cleanup(func() { syntheticResponsesUpstreamIDs.Delete(localWithLRU) })

	SetExternalPreviousResponseResolver(func(id string) (string, bool) {
		return "   \t\n  ", true
	})

	// Non-synthetic IDs fall through to passthrough.
	if got, ok := ResolvePreviousResponseID("  int_passthrough_ws  "); !ok || got != "int_passthrough_ws" {
		t.Fatalf("ResolvePreviousResponseID(non-synthetic) = (%q, %v), want (%q, true)", got, ok, "int_passthrough_ws")
	}

	// Synthetic IDs with a local LRU mapping fall back to the local LRU.
	if got, ok := ResolvePreviousResponseID(localWithLRU); !ok || got != "int_from_local_lru" {
		t.Fatalf("ResolvePreviousResponseID(localWithLRU) = (%q, %v), want (%q, true)", got, ok, "int_from_local_lru")
	}

	// Unmapped synthetic IDs fail to resolve rather than returning whitespace.
	if got, ok := ResolvePreviousResponseID(localWithoutLRU); ok || got != "" {
		t.Fatalf("ResolvePreviousResponseID(localWithoutLRU) = (%q, %v), want (\"\", false)", got, ok)
	}

	// End-to-end request conversion omits previous_interaction_id for plain follow-ups
	// and returns UncontinuablePreviousResponseError for orphan tool outputs.
	out, err := ConvertOpenAIResponsesRequestToInteractions("gemini-2.5-pro", []byte(`{"model":"gemini-2.5-pro","previous_response_id":"`+localWithoutLRU+`","input":"follow up"}`), false)
	if err != nil {
		t.Fatalf("ConvertOpenAIResponsesRequestToInteractions(plain) error = %v", err)
	}
	if ojson.GetBytesNoCopy(out, "previous_interaction_id").Exists() {
		t.Fatalf("whitespace-only external ID must not set previous_interaction_id. Output: %s", string(out))
	}

	_, err = ConvertOpenAIResponsesRequestToInteractions("gemini-2.5-pro", []byte(`{"model":"gemini-2.5-pro","previous_response_id":"`+localWithoutLRU+`","input":[{"type":"function_call_output","call_id":"call_1","output":"ok"}]}`), false)
	var uncontinuable *UncontinuablePreviousResponseError
	if !errors.As(err, &uncontinuable) {
		t.Fatalf("expected *UncontinuablePreviousResponseError, got %T (%v)", err, err)
	}
	if uncontinuable.StatusCode() != 400 {
		t.Fatalf("StatusCode() = %d, want 400", uncontinuable.StatusCode())
	}
}

func TestExternalPreviousResponseResolver_RejectsSyntheticIDWithFallback(t *testing.T) {
	t.Cleanup(func() { SetExternalPreviousResponseResolver(nil) })

	const localWithLRU = "resp_local_ext_synth_lru"
	const localWithoutLRU = "resp_local_ext_synth_unmapped"
	recordSyntheticResponsesUpstreamID(localWithLRU, "int_lru_fallback_42")
	t.Cleanup(func() { syntheticResponsesUpstreamIDs.Delete(localWithLRU) })

	for _, badReturn := range []string{"resp_local_bad", "  resp_local_padded_bad  "} {
		t.Run(badReturn, func(t *testing.T) {
			SetExternalPreviousResponseResolver(func(id string) (string, bool) {
				return badReturn, true
			})

			// Non-synthetic ID falls through to passthrough.
			if got, ok := ResolvePreviousResponseID("int_real_passthrough"); !ok || got != "int_real_passthrough" {
				t.Fatalf("ResolvePreviousResponseID(non-synthetic) = (%q, %v), want (%q, true)", got, ok, "int_real_passthrough")
			}

			// Synthetic ID with local LRU entry falls back to local LRU.
			if got, ok := ResolvePreviousResponseID(localWithLRU); !ok || got != "int_lru_fallback_42" {
				t.Fatalf("ResolvePreviousResponseID(localWithLRU) = (%q, %v), want (%q, true)", got, ok, "int_lru_fallback_42")
			}

			// Synthetic ID without local LRU entry fails cleanly.
			if got, ok := ResolvePreviousResponseID(localWithoutLRU); ok || got != "" {
				t.Fatalf("ResolvePreviousResponseID(localWithoutLRU) = (%q, %v), want (\"\", false)", got, ok)
			}

			// Orphan function_call_output fails with UncontinuablePreviousResponseError.
			_, err := ConvertOpenAIResponsesRequestToInteractions("gemini-2.5-pro", []byte(`{"model":"gemini-2.5-pro","previous_response_id":"`+localWithoutLRU+`","input":[{"type":"function_call_output","call_id":"call_1","output":"ok"}]}`), false)
			var uncontinuable *UncontinuablePreviousResponseError
			if !errors.As(err, &uncontinuable) {
				t.Fatalf("expected *UncontinuablePreviousResponseError, got %T (%v)", err, err)
			}
		})
	}
}

func TestExternalPreviousResponseResolver_NilReset(t *testing.T) {
	t.Cleanup(func() { SetExternalPreviousResponseResolver(nil) })

	const localID = "resp_local_ext_reset"
	called := 0
	SetExternalPreviousResponseResolver(func(id string) (string, bool) {
		called++
		return "int_before_reset", true
	})

	if got, ok := ResolvePreviousResponseID(localID); !ok || got != "int_before_reset" {
		t.Fatalf("before reset: ResolvePreviousResponseID = (%q, %v), want (%q, true)", got, ok, "int_before_reset")
	}
	if called != 1 {
		t.Fatalf("before reset: called = %d, want 1", called)
	}

	SetExternalPreviousResponseResolver(nil)

	if got, ok := ResolvePreviousResponseID(localID); ok || got != "" {
		t.Fatalf("after reset: ResolvePreviousResponseID = (%q, %v), want (\"\", false)", got, ok)
	}
	if called != 1 {
		t.Fatalf("after reset: resolver should not be called again, called = %d", called)
	}
}

func TestExternalPreviousResponseResolver_ConcurrentRace(t *testing.T) {
	t.Cleanup(func() { SetExternalPreviousResponseResolver(nil) })

	const localID = "resp_local_ext_race"
	const lruID = "int_race_lru"
	recordSyntheticResponsesUpstreamID(localID, lruID)
	t.Cleanup(func() { syntheticResponsesUpstreamIDs.Delete(localID) })

	resolverA := func(id string) (string, bool) { return "  int_race_a  ", true }
	resolverB := func(id string) (string, bool) { return "  resp_local_invalid  ", true }
	resolverC := func(id string) (string, bool) { return "   ", true }

	const writers = 4
	const readers = 8
	const iterations = 500

	var wg sync.WaitGroup
	wg.Add(writers + readers)

	for w := 0; w < writers; w++ {
		w := w
		go func() {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				switch (w + i) % 4 {
				case 0:
					SetExternalPreviousResponseResolver(resolverA)
				case 1:
					SetExternalPreviousResponseResolver(resolverB)
				case 2:
					SetExternalPreviousResponseResolver(resolverC)
				default:
					SetExternalPreviousResponseResolver(nil)
				}
			}
		}()
	}

	for r := 0; r < readers; r++ {
		go func() {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				got, ok := ResolvePreviousResponseID(localID)
				if !ok {
					t.Errorf("ResolvePreviousResponseID(%q) unexpectedly returned ok=false", localID)
					return
				}
				if got != "int_race_a" && got != lruID {
					t.Errorf("ResolvePreviousResponseID(%q) = %q, want %q or %q", localID, got, "int_race_a", lruID)
					return
				}
			}
		}()
	}

	wg.Wait()
}

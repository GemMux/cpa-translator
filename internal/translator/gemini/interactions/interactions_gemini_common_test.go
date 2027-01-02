package interactions

import (
	"testing"

	"github.com/MoeForge/moego/ojson"
	"github.com/gemmux/cpa-translator/internal/util"
)

func TestConvertGeminiRequestToInteractionsFunctionCall(t *testing.T) {
	out, err := ConvertGeminiRequestToInteractions("gemini-3.5-flash", []byte(`{"model":"gemini-3.5-flash","contents":[{"role":"model","parts":[{"functionCall":{"name":"lookup","args":{"q":"x"}}}]},{"role":"user","parts":[{"functionResponse":{"name":"lookup","response":{"ok":true}}}]}]}`), false)
	if err != nil {
		t.Fatalf("ConvertGeminiRequestToInteractions error: %v", err)
	}
	if got := ojson.GetBytesNoCopy(out, "input.0.type").String(); got != "function_call" {
		t.Fatalf("input.0.type = %q, want function_call", got)
	}
	if got := ojson.GetBytesNoCopy(out, "input.0.id").String(); got != "call_1" {
		t.Fatalf("input.0.id = %q, want call_1; out=%s", got, string(out))
	}
	if ojson.GetBytesNoCopy(out, "input.0.call_id").Exists() {
		t.Fatalf("input.0.call_id must not exist on function_call; out=%s", string(out))
	}
	if got := ojson.GetBytesNoCopy(out, "input.0.name").String(); got != "lookup" {
		t.Fatalf("input.0.name = %q, want lookup", got)
	}
	if got := ojson.GetBytesNoCopy(out, "input.1.type").String(); got != "function_result" {
		t.Fatalf("input.1.type = %q, want function_result", got)
	}
	if got := ojson.GetBytesNoCopy(out, "input.1.call_id").String(); got != "call_1" {
		t.Fatalf("input.1.call_id = %q, want call_1; out=%s", got, string(out))
	}
	if ojson.GetBytesNoCopy(out, "input.1.id").Exists() {
		t.Fatalf("input.1.id must not exist on function_result; out=%s", string(out))
	}
}

func TestConvertGeminiRequestToInteractionsFunctionCallPreservesID(t *testing.T) {
	out, err := ConvertGeminiRequestToInteractions("gemini-3.5-flash", []byte(`{"model":"gemini-3.5-flash","contents":[{"role":"model","parts":[{"functionCall":{"name":"lookup","id":"call_1","args":{"q":"x"}}}]},{"role":"user","parts":[{"functionResponse":{"name":"lookup","id":"call_1","response":{"ok":true}}}]}]}`), false)
	if err != nil {
		t.Fatalf("ConvertGeminiRequestToInteractions error: %v", err)
	}
	if got := ojson.GetBytesNoCopy(out, "input.0.id").String(); got != "call_1" {
		t.Fatalf("input.0.id = %q, want call_1; out=%s", got, string(out))
	}
	if ojson.GetBytesNoCopy(out, "input.0.call_id").Exists() {
		t.Fatalf("input.0.call_id must not exist on function_call; out=%s", string(out))
	}
	if got := ojson.GetBytesNoCopy(out, "input.1.call_id").String(); got != "call_1" {
		t.Fatalf("input.1.call_id = %q, want call_1; out=%s", got, string(out))
	}
	if ojson.GetBytesNoCopy(out, "input.1.id").Exists() {
		t.Fatalf("input.1.id must not exist on function_result; out=%s", string(out))
	}
}

func TestConvertGeminiRequestToInteractionsFunctionCallPreservesCallID(t *testing.T) {
	out, err := ConvertGeminiRequestToInteractions("gemini-3.5-flash", []byte(`{"model":"gemini-3.5-flash","contents":[{"role":"model","parts":[{"functionCall":{"name":"lookup","call_id":"call_request_1","args":{"q":"x"}}}]},{"role":"user","parts":[{"functionResponse":{"name":"lookup","call_id":"call_request_1","response":{"ok":true}}}]}]}`), false)
	if err != nil {
		t.Fatalf("ConvertGeminiRequestToInteractions error: %v", err)
	}
	if got := ojson.GetBytesNoCopy(out, "input.0.id").String(); got != "call_request_1" {
		t.Fatalf("input.0.id = %q, want call_request_1; out=%s", got, string(out))
	}
	if ojson.GetBytesNoCopy(out, "input.0.call_id").Exists() {
		t.Fatalf("input.0.call_id must not exist on function_call; out=%s", string(out))
	}
	if got := ojson.GetBytesNoCopy(out, "input.1.call_id").String(); got != "call_request_1" {
		t.Fatalf("input.1.call_id = %q, want call_request_1; out=%s", got, string(out))
	}
	if ojson.GetBytesNoCopy(out, "input.1.id").Exists() {
		t.Fatalf("input.1.id must not exist on function_result; out=%s", string(out))
	}
}

func TestConvertGeminiRequestToInteractionsFunctionCallIDPairing_Issue9396(t *testing.T) {
	assertStepSchema := func(t *testing.T, out []byte) {
		t.Helper()
		for i, step := range ojson.GetBytesNoCopy(out, "input").Array() {
			switch step.Get("type").String() {
			case "function_call":
				if step.Get("id").String() == "" {
					t.Fatalf("input[%d] function_call missing non-empty id: %s", i, step.Raw)
				}
				if step.Get("call_id").Exists() {
					t.Fatalf("input[%d] function_call must not have call_id: %s", i, step.Raw)
				}
			case "function_result":
				if step.Get("call_id").String() == "" {
					t.Fatalf("input[%d] function_result missing non-empty call_id: %s", i, step.Raw)
				}
				if step.Get("id").Exists() {
					t.Fatalf("input[%d] function_result must not have id: %s", i, step.Raw)
				}
			}
		}
	}

	t.Run("parallel_idless_duplicate_names_fifo_distinct", func(t *testing.T) {
		req := []byte(`{"model":"gemini-3.5-flash","contents":[
			{"role":"model","parts":[
				{"functionCall":{"name":"lookup","args":{"q":"first"}}},
				{"functionCall":{"name":"lookup","args":{"q":"second"}}}
			]},
			{"role":"user","parts":[
				{"functionResponse":{"name":"lookup","response":{"v":1}}},
				{"functionResponse":{"name":"lookup","response":{"v":2}}}
			]}
		]}`)
		out, err := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if err != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", err)
		}
		assertStepSchema(t, out)
		id0 := ojson.GetBytesNoCopy(out, "input.0.id").String()
		id1 := ojson.GetBytesNoCopy(out, "input.1.id").String()
		res0 := ojson.GetBytesNoCopy(out, "input.2.call_id").String()
		res1 := ojson.GetBytesNoCopy(out, "input.3.call_id").String()
		if id0 == id1 {
			t.Fatalf("parallel function_call IDs must be distinct, both got %q; out=%s", id0, string(out))
		}
		if res0 != id0 || res1 != id1 {
			t.Fatalf("FIFO pairing mismatch: calls=(%q,%q) results=(%q,%q); out=%s", id0, id1, res0, res1, string(out))
		}
	})

	t.Run("explicit_call_id_inherited_by_idless_result", func(t *testing.T) {
		req := []byte(`{"model":"gemini-3.5-flash","contents":[
			{"role":"model","parts":[{"functionCall":{"name":"lookup","id":"ext_call_1","args":{"q":"x"}}}]},
			{"role":"user","parts":[{"functionResponse":{"name":"lookup","response":{"ok":true}}}]}
		]}`)
		out, err := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if err != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", err)
		}
		assertStepSchema(t, out)
		if got := ojson.GetBytesNoCopy(out, "input.0.id").String(); got != "ext_call_1" {
			t.Fatalf("input.0.id = %q, want ext_call_1", got)
		}
		if got := ojson.GetBytesNoCopy(out, "input.1.call_id").String(); got != "ext_call_1" {
			t.Fatalf("input.1.call_id = %q, want ext_call_1", got)
		}
	})

	t.Run("idless_call_inherits_explicit_result_id", func(t *testing.T) {
		req := []byte(`{"model":"gemini-3.5-flash","contents":[
			{"role":"model","parts":[{"functionCall":{"name":"lookup","args":{"q":"x"}}}]},
			{"role":"user","parts":[{"functionResponse":{"name":"lookup","id":"external_123","response":{"ok":true}}}]}
		]}`)
		out, err := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if err != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", err)
		}
		assertStepSchema(t, out)
		if got := ojson.GetBytesNoCopy(out, "input.0.id").String(); got != "external_123" {
			t.Fatalf("input.0.id = %q, want external_123; out=%s", got, string(out))
		}
		if got := ojson.GetBytesNoCopy(out, "input.1.call_id").String(); got != "external_123" {
			t.Fatalf("input.1.call_id = %q, want external_123; out=%s", got, string(out))
		}
	})

	t.Run("duplicate_name_parallel_idless_result_before_explicit_result", func(t *testing.T) {
		req := []byte(`{"model":"gemini-3.5-flash","contents":[
			{"role":"model","parts":[
				{"functionCall":{"name":"lookup","id":"A","args":{"q":"1"}}},
				{"functionCall":{"name":"lookup","args":{"q":"2"}}}
			]},
			{"role":"user","parts":[
				{"functionResponse":{"name":"lookup","response":{"v":"for_idless"}}},
				{"functionResponse":{"name":"lookup","id":"A","response":{"v":"for_A"}}}
			]}
		]}`)
		out, err := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if err != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", err)
		}
		assertStepSchema(t, out)
		call0 := ojson.GetBytesNoCopy(out, "input.0.id").String()
		call1 := ojson.GetBytesNoCopy(out, "input.1.id").String()
		res0 := ojson.GetBytesNoCopy(out, "input.2.call_id").String()
		res1 := ojson.GetBytesNoCopy(out, "input.3.call_id").String()
		if call0 != "A" || res1 != "A" {
			t.Fatalf("explicit ID A must pair call0 and res1: call0=%q res1=%q; out=%s", call0, res1, string(out))
		}
		if call1 == "A" || call1 == "" || res0 != call1 {
			t.Fatalf("idless call1 and res0 must share distinct synthesized ID: call1=%q res0=%q; out=%s", call1, res0, string(out))
		}
	})

	t.Run("duplicate_name_parallel_mixed_distinct_one_sided_explicit_ids", func(t *testing.T) {
		req := []byte(`{"model":"gemini-3.5-flash","contents":[
			{"role":"model","parts":[
				{"functionCall":{"name":"lookup","args":{"q":"1"}}},
				{"functionCall":{"name":"lookup","id":"A","args":{"q":"2"}}}
			]},
			{"role":"user","parts":[
				{"functionResponse":{"name":"lookup","response":{"v":"for_A"}}},
				{"functionResponse":{"name":"lookup","id":"B","response":{"v":"for_idless"}}}
			]}
		]}`)
		out, err := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if err != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", err)
		}
		assertStepSchema(t, out)
		call0 := ojson.GetBytesNoCopy(out, "input.0.id").String()
		call1 := ojson.GetBytesNoCopy(out, "input.1.id").String()
		res0 := ojson.GetBytesNoCopy(out, "input.2.call_id").String()
		res1 := ojson.GetBytesNoCopy(out, "input.3.call_id").String()
		if call0 != "B" || res1 != "B" || call1 != "A" || res0 != "A" {
			t.Fatalf("expected one-sided explicit IDs to pair cleanly: calls=(%q,%q) results=(%q,%q); out=%s", call0, call1, res0, res1, string(out))
		}
	})

	t.Run("duplicate_name_parallel_preserves_fifo_when_single_side_has_explicit_id", func(t *testing.T) {
		req := []byte(`{"model":"gemini-3.5-flash","contents":[
			{"role":"model","parts":[
				{"functionCall":{"name":"lookup","args":{"q":"1"}}},
				{"functionCall":{"name":"lookup","args":{"q":"2"}}}
			]},
			{"role":"user","parts":[
				{"functionResponse":{"name":"lookup","response":{"v":1}}},
				{"functionResponse":{"name":"lookup","id":"ext_2","response":{"v":2}}}
			]}
		]}`)
		out, err := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if err != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", err)
		}
		assertStepSchema(t, out)
		call0 := ojson.GetBytesNoCopy(out, "input.0.id").String()
		call1 := ojson.GetBytesNoCopy(out, "input.1.id").String()
		res0 := ojson.GetBytesNoCopy(out, "input.2.call_id").String()
		res1 := ojson.GetBytesNoCopy(out, "input.3.call_id").String()
		if call0 != "call_1" || res0 != "call_1" || call1 != "ext_2" || res1 != "ext_2" {
			t.Fatalf("expected positional FIFO pairing: calls=(%q,%q) results=(%q,%q); out=%s", call0, call1, res0, res1, string(out))
		}
	})

	t.Run("nameless_result_pairs_with_named_idless_call_despite_unrelated_named_explicit_result", func(t *testing.T) {
		req := []byte(`{"model":"gemini-3.5-flash","contents":[
			{"role":"model","parts":[
				{"functionCall":{"name":"tool_a","args":{}}}
			]},
			{"role":"user","parts":[
				{"functionResponse":{"response":{"v":"nameless_match"}}},
				{"functionResponse":{"name":"tool_b","id":"orphan_b","response":{"v":"unrelated"}}}
			]}
		]}`)
		out, err := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if err != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", err)
		}
		assertStepSchema(t, out)
		call0 := ojson.GetBytesNoCopy(out, "input.0.id").String()
		res0 := ojson.GetBytesNoCopy(out, "input.1.call_id").String()
		res1 := ojson.GetBytesNoCopy(out, "input.2.call_id").String()
		if call0 != "call_1" || res0 != "call_1" || res1 != "orphan_b" {
			t.Fatalf("expected nameless result to pair with tool_a without being blocked by tool_b: call0=%q res0=%q res1=%q; out=%s", call0, res0, res1, string(out))
		}
	})

	t.Run("duplicate_name_parallel_explicit_result_before_idless_result", func(t *testing.T) {
		req := []byte(`{"model":"gemini-3.5-flash","contents":[
			{"role":"model","parts":[
				{"functionCall":{"name":"lookup","args":{"q":"1"}}},
				{"functionCall":{"name":"lookup","id":"A","args":{"q":"2"}}}
			]},
			{"role":"user","parts":[
				{"functionResponse":{"name":"lookup","id":"A","response":{"v":"for_A"}}},
				{"functionResponse":{"name":"lookup","response":{"v":"for_idless"}}}
			]}
		]}`)
		out, err := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if err != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", err)
		}
		assertStepSchema(t, out)
		call0 := ojson.GetBytesNoCopy(out, "input.0.id").String()
		call1 := ojson.GetBytesNoCopy(out, "input.1.id").String()
		res0 := ojson.GetBytesNoCopy(out, "input.2.call_id").String()
		res1 := ojson.GetBytesNoCopy(out, "input.3.call_id").String()
		if call1 != "A" || res0 != "A" {
			t.Fatalf("explicit ID A must pair call1 and res0: call1=%q res0=%q; out=%s", call1, res0, string(out))
		}
		if call0 == "A" || call0 == "" || res1 != call0 {
			t.Fatalf("idless call0 and res1 must share distinct synthesized ID: call0=%q res1=%q; out=%s", call0, res1, string(out))
		}
	})

	t.Run("different_names_reversed_results_preserve_order", func(t *testing.T) {
		req := []byte(`{"model":"gemini-3.5-flash","contents":[
			{"role":"model","parts":[
				{"functionCall":{"name":"weather","args":{"city":"NYC"}}},
				{"functionCall":{"name":"time","args":{"tz":"UTC"}}}
			]},
			{"role":"user","parts":[
				{"functionResponse":{"name":"time","response":{"now":"12:00"}}},
				{"functionResponse":{"name":"weather","response":{"temp":20}}}
			]}
		]}`)
		out, err := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if err != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", err)
		}
		assertStepSchema(t, out)
		weatherID := ojson.GetBytesNoCopy(out, "input.0.id").String()
		timeID := ojson.GetBytesNoCopy(out, "input.1.id").String()
		if ojson.GetBytesNoCopy(out, "input.2.name").String() != "time" || ojson.GetBytesNoCopy(out, "input.2.call_id").String() != timeID {
			t.Fatalf("first result should remain time paired with %q; out=%s", timeID, string(out))
		}
		if ojson.GetBytesNoCopy(out, "input.3.name").String() != "weather" || ojson.GetBytesNoCopy(out, "input.3.call_id").String() != weatherID {
			t.Fatalf("second result should remain weather paired with %q; out=%s", weatherID, string(out))
		}
	})

	t.Run("avoids_collision_with_later_explicit_ids_on_call_or_result", func(t *testing.T) {
		req := []byte(`{"model":"gemini-3.5-flash","contents":[
			{"role":"model","parts":[{"functionCall":{"name":"first","args":{}}}]},
			{"role":"user","parts":[{"functionResponse":{"name":"first","response":{"ok":true}}}]},
			{"role":"model","parts":[
				{"functionCall":{"name":"second","id":"call_1","args":{}}},
				{"functionCall":{"name":"third","args":{}}}
			]},
			{"role":"user","parts":[
				{"functionResponse":{"name":"second","id":"call_1","response":{"ok":true}}},
				{"functionResponse":{"name":"third","id":"call_2","response":{"ok":true}}}
			]}
		]}`)
		out, err := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if err != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", err)
		}
		assertStepSchema(t, out)
		firstID := ojson.GetBytesNoCopy(out, "input.0.id").String()
		if firstID == "call_1" || firstID == "call_2" {
			t.Fatalf("synthesized ID %q collided with later explicit IDs call_1/call_2; out=%s", firstID, string(out))
		}
		if got := ojson.GetBytesNoCopy(out, "input.1.call_id").String(); got != firstID {
			t.Fatalf("first result call_id = %q, want %q", got, firstID)
		}
		if got := ojson.GetBytesNoCopy(out, "input.2.id").String(); got != "call_1" {
			t.Fatalf("second call id = %q, want call_1", got)
		}
		if got := ojson.GetBytesNoCopy(out, "input.3.id").String(); got != "call_2" {
			t.Fatalf("third call id = %q, want call_2 (inherited from result)", got)
		}
	})

	t.Run("blank_id_falls_back_to_call_id", func(t *testing.T) {
		req := []byte(`{"model":"gemini-3.5-flash","contents":[
			{"role":"model","parts":[{"functionCall":{"name":"lookup","id":"   ","call_id":"valid_fc","args":{}}}]},
			{"role":"user","parts":[{"functionResponse":{"name":"lookup","id":"","call_id":"valid_fc","response":{"ok":true}}}]}
		]}`)
		out, err := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if err != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", err)
		}
		assertStepSchema(t, out)
		if got := ojson.GetBytesNoCopy(out, "input.0.id").String(); got != "valid_fc" {
			t.Fatalf("input.0.id = %q, want valid_fc", got)
		}
		if got := ojson.GetBytesNoCopy(out, "input.1.call_id").String(); got != "valid_fc" {
			t.Fatalf("input.1.call_id = %q, want valid_fc", got)
		}
	})

	t.Run("empty_text_with_null_function_call_does_not_emit_bogus_call", func(t *testing.T) {
		req := []byte(`{"model":"gemini-3.5-flash","contents":[
			{"role":"model","parts":[
				{"text":"","functionCall":null},
				{"functionCall":{"name":"time","args":{}}}
			]},
			{"role":"user","parts":[
				{"functionResponse":{"name":"time","response":{"now":"12"}}}
			]}
		]}`)
		out, err := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if err != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", err)
		}
		assertStepSchema(t, out)
		if got := ojson.GetBytesNoCopy(out, "input.#").Int(); got != 2 {
			t.Fatalf("input len = %d, want 2 (no bogus function_call from empty text + null); out=%s", got, string(out))
		}
		if got := ojson.GetBytesNoCopy(out, "input.0.name").String(); got != "time" {
			t.Fatalf("input.0.name = %q, want time; out=%s", got, string(out))
		}
		if got := ojson.GetBytesNoCopy(out, "input.0.id").String(); got != "call_1" {
			t.Fatalf("input.0.id = %q, want call_1; out=%s", got, string(out))
		}
		if got := ojson.GetBytesNoCopy(out, "input.1.call_id").String(); got != "call_1" {
			t.Fatalf("input.1.call_id = %q, want call_1; out=%s", got, string(out))
		}
	})

	t.Run("empty_text_placeholder_user_turn_does_not_split_tool_wave", func(t *testing.T) {
		req := []byte(`{"model":"gemini-3.5-flash","contents":[
			{"role":"model","parts":[{"functionCall":{"name":"time","args":{}}}]},
			{"role":"user","parts":[{"text":""}]},
			{"role":"function","parts":[{"functionResponse":{"name":"time","response":{"now":"12"}}}]}
		]}`)
		out, err := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if err != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", err)
		}
		assertStepSchema(t, out)
		if got := ojson.GetBytesNoCopy(out, "input.0.id").String(); got != "call_1" {
			t.Fatalf("input.0.id = %q, want call_1; out=%s", got, string(out))
		}
		if got := ojson.GetBytesNoCopy(out, "input.1.call_id").String(); got != "call_1" {
			t.Fatalf("input.1.call_id = %q, want call_1; out=%s", got, string(out))
		}
	})

	t.Run("snake_case_parts_and_null_function_call", func(t *testing.T) {
		req := []byte(`{"model":"gemini-3.5-flash","contents":[
			{"role":"model","parts":[
				{"functionCall":null},
				{"function_call":{"name":"lookup","args":{"q":"snake"}}}
			]},
			{"role":"user","parts":[
				{"function_response":{"name":"lookup","response":{"ok":true}}}
			]}
		]}`)
		out, err := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if err != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", err)
		}
		assertStepSchema(t, out)
		if got := ojson.GetBytesNoCopy(out, "input.#").Int(); got != 2 {
			t.Fatalf("input len = %d, want 2; out=%s", got, string(out))
		}
		if got := ojson.GetBytesNoCopy(out, "input.0.id").String(); got != "call_1" {
			t.Fatalf("input.0.id = %q, want call_1", got)
		}
		if got := ojson.GetBytesNoCopy(out, "input.1.call_id").String(); got != "call_1" {
			t.Fatalf("input.1.call_id = %q, want call_1", got)
		}
	})

	t.Run("results_split_across_consecutive_user_and_function_contents", func(t *testing.T) {
		req := []byte(`{"model":"gemini-3.5-flash","contents":[
			{"role":"model","parts":[
				{"functionCall":{"name":"f1","args":{}}},
				{"functionCall":{"name":"f2","args":{}}}
			]},
			{"role":"function","parts":[{"functionResponse":{"name":"f1","response":{"v":1}}}]},
			{"role":"user","parts":[{"functionResponse":{"name":"f2","response":{"v":2}}}]}
		]}`)
		out, err := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if err != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", err)
		}
		assertStepSchema(t, out)
		id0 := ojson.GetBytesNoCopy(out, "input.0.id").String()
		id1 := ojson.GetBytesNoCopy(out, "input.1.id").String()
		if got := ojson.GetBytesNoCopy(out, "input.2.call_id").String(); got != id0 {
			t.Fatalf("input.2.call_id = %q, want %q", got, id0)
		}
		if got := ojson.GetBytesNoCopy(out, "input.3.call_id").String(); got != id1 {
			t.Fatalf("input.3.call_id = %q, want %q", got, id1)
		}
	})

	t.Run("thought_summary_with_signed_idless_function_call", func(t *testing.T) {
		const sig = "sig_fc_idless"
		req := []byte(`{"model":"gemini-3.5-flash","contents":[
			{"role":"model","parts":[
				{"thought":true,"text":"planning"},
				{"thoughtSignature":"sig_fc_idless","functionCall":{"name":"lookup","args":{"q":"x"}}}
			]},
			{"role":"user","parts":[
				{"functionResponse":{"name":"lookup","response":{"ok":true}}}
			]}
		]}`)
		out, err := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if err != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", err)
		}
		assertStepSchema(t, out)
		if got := ojson.GetBytesNoCopy(out, "input.#").Int(); got != 3 {
			t.Fatalf("input len = %d, want 3 (thought, function_call, function_result); out=%s", got, string(out))
		}
		if ojson.GetBytesNoCopy(out, "input.0.type").String() != "thought" || ojson.GetBytesNoCopy(out, "input.0.signature").String() != sig {
			t.Fatalf("expected merged thought step at input.0; out=%s", string(out))
		}
		if ojson.GetBytesNoCopy(out, "input.1.id").String() != "call_1" || ojson.GetBytesNoCopy(out, "input.2.call_id").String() != "call_1" {
			t.Fatalf("expected paired call_1 across signed call and result; out=%s", string(out))
		}
	})

	t.Run("deterministic_across_stream_modes", func(t *testing.T) {
		req := []byte(`{"model":"gemini-3.5-flash","contents":[
			{"role":"model","parts":[{"functionCall":{"name":"lookup","args":{}}}]},
			{"role":"user","parts":[{"functionResponse":{"name":"lookup","response":{"ok":true}}}]}
		]}`)
		nonStream, err1 := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		streamOut, err2 := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, true)
		if err1 != nil || err2 != nil {
			t.Fatalf("unexpected errors: %v / %v", err1, err2)
		}
		if ojson.GetBytesNoCopy(nonStream, "input.0.id").String() != ojson.GetBytesNoCopy(streamOut, "input.0.id").String() ||
			ojson.GetBytesNoCopy(nonStream, "input.1.call_id").String() != ojson.GetBytesNoCopy(streamOut, "input.1.call_id").String() {
			t.Fatalf("non-deterministic IDs between stream=false (%s) and stream=true (%s)", string(nonStream), string(streamOut))
		}
	})

	t.Run("abandoned_wave_does_not_leak_into_later_same_name_wave", func(t *testing.T) {
		req := []byte(`{"model":"gemini-3.5-flash","contents":[
			{"role":"model","parts":[{"functionCall":{"name":"lookup","args":{"q":"abandoned"}}}]},
			{"role":"user","parts":[{"text":"ignore that, try again"}]},
			{"role":"model","parts":[{"functionCall":{"name":"lookup","args":{"q":"fresh"}}}]},
			{"role":"user","parts":[{"functionResponse":{"name":"lookup","response":{"ok":true}}}]}
		]}`)
		out, err := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if err != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", err)
		}
		assertStepSchema(t, out)
		abandonedID := ojson.GetBytesNoCopy(out, "input.0.id").String()
		freshCallID := ojson.GetBytesNoCopy(out, "input.2.id").String()
		freshResID := ojson.GetBytesNoCopy(out, "input.3.call_id").String()
		if abandonedID == freshCallID {
			t.Fatalf("abandoned and fresh calls must have distinct IDs: %q; out=%s", abandonedID, string(out))
		}
		if freshResID != freshCallID {
			t.Fatalf("fresh result call_id = %q, want fresh call id %q (not abandoned %q); out=%s", freshResID, freshCallID, abandonedID, string(out))
		}
	})

	t.Run("orphan_idless_result_gets_non_empty_call_id", func(t *testing.T) {
		req := []byte(`{"model":"gemini-3.5-flash","contents":[
			{"role":"user","parts":[{"functionResponse":{"name":"lookup","response":{"ok":true}}}]}
		]}`)
		out, err := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if err != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", err)
		}
		assertStepSchema(t, out)
		if got := ojson.GetBytesNoCopy(out, "input.#").Int(); got != 1 {
			t.Fatalf("input len = %d, want 1 (must not fabricate function_call); out=%s", got, string(out))
		}
		if got := ojson.GetBytesNoCopy(out, "input.0.call_id").String(); got != "call_1" {
			t.Fatalf("input.0.call_id = %q, want call_1", got)
		}
	})

	t.Run("round_trip_reverse_to_gemini", func(t *testing.T) {
		req := []byte(`{"model":"gemini-3.5-flash","contents":[
			{"role":"model","parts":[
				{"functionCall":{"name":"lookup","args":{"q":"one"}}},
				{"functionCall":{"name":"lookup","id":"explicit_2","args":{"q":"two"}}}
			]},
			{"role":"user","parts":[
				{"functionResponse":{"name":"lookup","response":{"v":1}}},
				{"functionResponse":{"name":"lookup","response":{"v":2}}}
			]}
		]}`)
		rawOut, err := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if err != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", err)
		}
		assertStepSchema(t, rawOut)
		rawID0 := ojson.GetBytesNoCopy(rawOut, "input.0.id").String()
		rawID1 := ojson.GetBytesNoCopy(rawOut, "input.1.id").String()
		if rawID1 != "explicit_2" || ojson.GetBytesNoCopy(rawOut, "input.2.call_id").String() != rawID0 || ojson.GetBytesNoCopy(rawOut, "input.3.call_id").String() != "explicit_2" {
			t.Fatalf("unexpected raw translator pairing: %s", string(rawOut))
		}

		// Reverse translation back to Gemini must preserve paired IDs.
		backToGemini, err := ConvertInteractionsRequestToGemini("gemini-3.5-flash", rawOut, false)
		if err != nil {
			t.Fatalf("ConvertInteractionsRequestToGemini error: %v", err)
		}
		if ojson.GetBytesNoCopy(backToGemini, "contents.0.parts.0.functionCall.id").String() != rawID0 ||
			ojson.GetBytesNoCopy(backToGemini, "contents.0.parts.1.functionCall.id").String() != "explicit_2" ||
			ojson.GetBytesNoCopy(backToGemini, "contents.1.parts.0.functionResponse.id").String() != rawID0 ||
			ojson.GetBytesNoCopy(backToGemini, "contents.1.parts.1.functionResponse.id").String() != "explicit_2" {
			t.Fatalf("round-trip Gemini IDs mismatch: %s", string(backToGemini))
		}
	})
}

func TestConvertGeminiRequestToInteractionsFunctionCallIDPairing(t *testing.T) {
	t.Run("parallel_id_less_same_name_and_interleaved_waves_fifo_paired", func(t *testing.T) {
		req := []byte(`{
			"model": "gemini-3.5-flash",
			"contents": [
				{"role": "user", "parts": [{"text": "check files"}]},
				{"role": "model", "parts": [
					{"functionCall": {"name": "read_file", "args": {"path": "a.go"}}},
					{"functionCall": {"name": "search", "args": {"q": "foo"}}},
					{"functionCall": {"name": "read_file", "args": {"path": "b.go"}}}
				]},
				{"role": "user", "parts": [
					{"functionResponse": {"name": "search", "response": {"hits": 2}}},
					{"functionResponse": {"name": "read_file", "response": {"content": "A"}}},
					{"functionResponse": {"name": "read_file", "response": {"content": "B"}}}
				]},
				{"role": "model", "parts": [
					{"functionCall": {"name": "read_file", "args": {"path": "c.go"}}}
				]},
				{"role": "user", "parts": [
					{"functionResponse": {"name": "read_file", "response": {"content": "C"}}}
				]}
			]
		}`)

		out, errConvert := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if errConvert != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", errConvert)
		}
		outRepeat, errRepeat := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if errRepeat != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions repeat error: %v", errRepeat)
		}
		if string(out) != string(outRepeat) {
			t.Fatalf("expected deterministic output across runs:\nfirst:  %s\nsecond: %s", string(out), string(outRepeat))
		}

		steps := ojson.GetBytesNoCopy(out, "input").Array()
		if len(steps) != 9 {
			t.Fatalf("input len = %d, want 9; out=%s", len(steps), string(out))
		}

		wantCalls := []struct {
			idx  int
			name string
			id   string
		}{
			{1, "read_file", "call_1"},
			{2, "search", "call_2"},
			{3, "read_file", "call_3"},
			{7, "read_file", "call_4"},
		}
		for _, tc := range wantCalls {
			step := steps[tc.idx]
			if step.Get("type").String() != "function_call" || step.Get("name").String() != tc.name || step.Get("id").String() != tc.id {
				t.Fatalf("steps[%d] = %s, want function_call name=%q id=%q", tc.idx, step.Raw, tc.name, tc.id)
			}
			if step.Get("call_id").Exists() {
				t.Fatalf("steps[%d] must not include call_id: %s", tc.idx, step.Raw)
			}
		}

		wantResults := []struct {
			idx    int
			name   string
			callID string
		}{
			{4, "search", "call_2"},
			{5, "read_file", "call_1"},
			{6, "read_file", "call_3"},
			{8, "read_file", "call_4"},
		}
		for _, tc := range wantResults {
			step := steps[tc.idx]
			if step.Get("type").String() != "function_result" || step.Get("name").String() != tc.name || step.Get("call_id").String() != tc.callID {
				t.Fatalf("steps[%d] = %s, want function_result name=%q call_id=%q", tc.idx, step.Raw, tc.name, tc.callID)
			}
			if step.Get("id").Exists() {
				t.Fatalf("steps[%d] must not include id: %s", tc.idx, step.Raw)
			}
		}
	})

	t.Run("explicit_call_id_inherited_by_id_less_response", func(t *testing.T) {
		req := []byte(`{
			"model": "gemini-3.5-flash",
			"contents": [
				{"role": "model", "parts": [{"functionCall": {"id": "fc_explicit_99", "name": "lookup", "args": {"q": "x"}}}]},
				{"role": "user", "parts": [{"functionResponse": {"name": "lookup", "response": {"ok": true}}}]}
			]
		}`)

		out, errConvert := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if errConvert != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", errConvert)
		}
		steps := ojson.GetBytesNoCopy(out, "input").Array()
		if len(steps) != 2 {
			t.Fatalf("input len = %d, want 2; out=%s", len(steps), string(out))
		}
		if steps[0].Get("id").String() != "fc_explicit_99" || steps[0].Get("call_id").Exists() {
			t.Fatalf("steps[0] = %s, want id=fc_explicit_99 without call_id", steps[0].Raw)
		}
		if steps[1].Get("call_id").String() != "fc_explicit_99" || steps[1].Get("id").Exists() {
			t.Fatalf("steps[1] = %s, want call_id=fc_explicit_99 without id", steps[1].Raw)
		}
	})

	t.Run("mixed_explicit_and_id_less_avoids_synthetic_id_collision_and_out_of_order_explicit_response", func(t *testing.T) {
		req := []byte(`{
			"model": "gemini-3.5-flash",
			"contents": [
				{"role": "model", "parts": [
					{"functionCall": {"id": "call_1", "name": "lookup", "args": {"q": "first"}}},
					{"functionCall": {"name": "lookup", "args": {"q": "second"}}},
					{"functionCall": {"id": "call_2", "name": "lookup", "args": {"q": "third"}}}
				]},
				{"role": "user", "parts": [
					{"functionResponse": {"name": "lookup", "response": {"which": "second"}}},
					{"functionResponse": {"id": "call_1", "name": "lookup", "response": {"which": "first"}}},
					{"functionResponse": {"callId": "call_2", "response": {"which": "third"}}}
				]}
			]
		}`)

		out, errConvert := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if errConvert != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", errConvert)
		}
		steps := ojson.GetBytesNoCopy(out, "input").Array()
		if len(steps) != 6 {
			t.Fatalf("input len = %d, want 6; out=%s", len(steps), string(out))
		}
		if steps[0].Get("id").String() != "call_1" || steps[1].Get("id").String() != "call_3" || steps[2].Get("id").String() != "call_2" {
			t.Fatalf("call IDs = [%q, %q, %q], want [call_1, call_3, call_2]; out=%s",
				steps[0].Get("id").String(), steps[1].Get("id").String(), steps[2].Get("id").String(), string(out))
		}
		if steps[3].Get("call_id").String() != "call_3" || steps[4].Get("call_id").String() != "call_1" || steps[5].Get("call_id").String() != "call_2" {
			t.Fatalf("result call_ids = [%q, %q, %q], want [call_3, call_1, call_2]; out=%s",
				steps[3].Get("call_id").String(), steps[4].Get("call_id").String(), steps[5].Get("call_id").String(), string(out))
		}
	})

	t.Run("snake_case_blank_ids_and_orphan_response", func(t *testing.T) {
		req := []byte(`{
			"model": "gemini-3.5-flash",
			"contents": [
				{"role": "model", "parts": [
					{"function_call": {"id": "   ", "name": "lookup", "args": {"q": "x"}}}
				]},
				{"role": "user", "parts": [
					{"function_response": {"name": "unrelated_orphan", "response": {"ok": false}}},
					{"function_response": {"id": "", "name": "lookup", "response": {"ok": true}}}
				]}
			]
		}`)

		out, errConvert := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if errConvert != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", errConvert)
		}
		steps := ojson.GetBytesNoCopy(out, "input").Array()
		if len(steps) != 3 {
			t.Fatalf("input len = %d, want 3; out=%s", len(steps), string(out))
		}
		if steps[0].Get("id").String() != "call_1" || steps[0].Get("call_id").Exists() {
			t.Fatalf("steps[0] = %s, want synthesized id=call_1 without call_id", steps[0].Raw)
		}
		if steps[1].Get("call_id").String() != "call_2" || steps[1].Get("id").Exists() {
			t.Fatalf("steps[1] = %s, want fresh orphan call_id=call_2 without stealing lookup", steps[1].Raw)
		}
		if steps[2].Get("call_id").String() != "call_1" || steps[2].Get("id").Exists() {
			t.Fatalf("steps[2] = %s, want paired call_id=call_1", steps[2].Raw)
		}
	})

	t.Run("id_less_call_with_explicit_result_id_binds_and_does_not_poison_next_turn", func(t *testing.T) {
		req := []byte(`{
			"model": "gemini-3.5-flash",
			"contents": [
				{"role": "model", "parts": [{"functionCall": {"name": "lookup", "args": {"q": "first"}}}]},
				{"role": "user", "parts": [{"functionResponse": {"id": "call_1", "name": "lookup", "response": {"ok": 1}}}]},
				{"role": "model", "parts": [{"functionCall": {"name": "lookup", "args": {"q": "second"}}}]},
				{"role": "user", "parts": [{"functionResponse": {"name": "lookup", "response": {"ok": 2}}}]}
			]
		}`)

		out, errConvert := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if errConvert != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", errConvert)
		}
		steps := ojson.GetBytesNoCopy(out, "input").Array()
		if len(steps) != 4 {
			t.Fatalf("input len = %d, want 4; out=%s", len(steps), string(out))
		}
		if steps[0].Get("id").String() != "call_1" || steps[0].Get("call_id").Exists() {
			t.Fatalf("turn 1 function_call = %s, want id=call_1 without call_id", steps[0].Raw)
		}
		if steps[1].Get("call_id").String() != "call_1" || steps[1].Get("id").Exists() {
			t.Fatalf("turn 1 function_result = %s, want call_id=call_1 without id", steps[1].Raw)
		}
		if steps[2].Get("id").String() != "call_2" || steps[2].Get("call_id").Exists() {
			t.Fatalf("turn 2 function_call = %s, want id=call_2 without call_id", steps[2].Raw)
		}
		if steps[3].Get("call_id").String() != "call_2" || steps[3].Get("id").Exists() {
			t.Fatalf("turn 2 function_result = %s, want call_id=call_2 without id", steps[3].Raw)
		}
	})

	t.Run("parallel_id_less_calls_with_mixed_id_less_and_explicit_results", func(t *testing.T) {
		req := []byte(`{
			"model": "gemini-3.5-flash",
			"contents": [
				{"role": "model", "parts": [
					{"functionCall": {"name": "lookup", "args": {"q": "first"}}},
					{"functionCall": {"name": "lookup", "args": {"q": "second"}}}
				]},
				{"role": "user", "parts": [
					{"functionResponse": {"name": "lookup", "response": {"which": "first"}}},
					{"functionResponse": {"id": "call_1", "name": "lookup", "response": {"which": "second"}}}
				]},
				{"role": "model", "parts": [
					{"functionCall": {"name": "lookup", "args": {"q": "third"}}}
				]},
				{"role": "user", "parts": [
					{"functionResponse": {"name": "lookup", "response": {"which": "third"}}}
				]}
			]
		}`)

		out, errConvert := ConvertGeminiRequestToInteractions("gemini-3.5-flash", req, false)
		if errConvert != nil {
			t.Fatalf("ConvertGeminiRequestToInteractions error: %v", errConvert)
		}
		steps := ojson.GetBytesNoCopy(out, "input").Array()
		if len(steps) != 6 {
			t.Fatalf("input len = %d, want 6; out=%s", len(steps), string(out))
		}
		if steps[0].Get("id").String() != "call_2" || steps[1].Get("id").String() != "call_1" {
			t.Fatalf("wave 1 call IDs = [%q, %q], want [call_2, call_1]; out=%s",
				steps[0].Get("id").String(), steps[1].Get("id").String(), string(out))
		}
		if steps[2].Get("call_id").String() != "call_2" || steps[3].Get("call_id").String() != "call_1" {
			t.Fatalf("wave 1 result call_ids = [%q, %q], want [call_2, call_1]; out=%s",
				steps[2].Get("call_id").String(), steps[3].Get("call_id").String(), string(out))
		}
		if steps[4].Get("id").String() != "call_3" || steps[5].Get("call_id").String() != "call_3" {
			t.Fatalf("turn 2 pair = (%q, %q), want (call_3, call_3); out=%s",
				steps[4].Get("id").String(), steps[5].Get("call_id").String(), string(out))
		}
	})
}

func TestNormalizeGeminiResponseFormatForInteractionsDoc_ImageConfigEscaping(t *testing.T) {
	outDoc := ojson.NewDocString(`{}`)
	genCfg := ojson.Parse(`{
		"responseModalities": ["IMAGE"],
		"imageConfig": {
			"aspectRatio": "16:9",
			":type": "text",
			"a.100": "literal",
			"100": "num_val",
			"16777216": "huge_val",
			"-1": "neg_one"
		}
	}`)

	normalizeGeminiResponseFormatForInteractionsDoc(outDoc, genCfg)

	parsed := ojson.Parse(outDoc.String())
	rf := parsed.Get("response_format")
	if !rf.IsObject() {
		t.Fatalf("response_format is not an object (type=%v): %s", rf.Type, outDoc.String())
	}
	if got := rf.Get("type").String(); got != "image" {
		t.Fatalf("response_format.type = %q, want image; out=%s", got, outDoc.String())
	}
	if got := rf.Get("aspect_ratio").String(); got != "16:9" {
		t.Fatalf("response_format.aspect_ratio = %q, want 16:9; out=%s", got, outDoc.String())
	}
	if rf.Get("a").Exists() {
		t.Fatalf("dotted key a.100 unexpectedly created nested container 'a'; out=%s", outDoc.String())
	}
	for key, want := range map[string]string{
		":type":    "text",
		"a.100":    "literal",
		"100":      "num_val",
		"16777216": "huge_val",
		"-1":       "neg_one",
	} {
		if got := rf.Get(util.EscapeOJSONSetPathKey(key)).String(); got != want {
			t.Fatalf("response_format[%q] = %q, want %q; out=%s", key, got, want, outDoc.String())
		}
	}
}

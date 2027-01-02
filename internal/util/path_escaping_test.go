package util

import (
	"testing"

	"github.com/MoeForge/moego/ojson"
)

func TestEscapeOJSONSetPathKey_RoundTrip(t *testing.T) {
	keys := []string{
		":maxOutputTokens",
		":thinkingBudget",
		":x",
		"a|b",
		"a#b",
		"a@b",
		"[bracket]",
		"{brace}",
		"!bang",
		`a.b*c?d\e`,
		":a|b#c@d",
	}

	doc := ojson.NewDocString(`{"maxOutputTokens":500,"thinkingBudget":2048,"x":"keep","a":"keep_a"}`)
	for _, k := range keys {
		escaped := EscapeOJSONSetPathKey(k)
		if err := doc.SetRaw(escaped, `"val"`); err != nil {
			t.Fatalf("SetRaw(%q -> %q) error = %v", k, escaped, err)
		}
		got := doc.Get(escaped)
		if !got.Exists() || got.String() != "val" {
			t.Fatalf("Get(%q -> %q) = %s, want \"val\"; doc=%s", k, escaped, got.Raw, doc.String())
		}
	}

	// Verify canonical sibling keys were not overwritten.
	if got := doc.Get("maxOutputTokens").Int(); got != 500 {
		t.Fatalf("maxOutputTokens = %d, want 500; doc=%s", got, doc.String())
	}
	if got := doc.Get("thinkingBudget").Int(); got != 2048 {
		t.Fatalf("thinkingBudget = %d, want 2048; doc=%s", got, doc.String())
	}
	if got := doc.Get("x").String(); got != "keep" {
		t.Fatalf("x = %q, want keep; doc=%s", got, doc.String())
	}
	if got := doc.Get("a").String(); got != "keep_a" {
		t.Fatalf("a = %q, want keep_a; doc=%s", got, doc.String())
	}

	// Verify deleting every special key leaves sibling keys intact.
	for _, k := range keys {
		escaped := EscapeOJSONSetPathKey(k)
		if err := doc.Delete(escaped); err != nil {
			t.Fatalf("Delete(%q -> %q) error = %v", k, escaped, err)
		}
		if doc.Get(escaped).Exists() {
			t.Fatalf("key %q still exists after Delete; doc=%s", k, doc.String())
		}
	}
	if got := doc.Get("maxOutputTokens").Int(); got != 500 || doc.Get("x").String() != "keep" || doc.Get("a").String() != "keep_a" {
		t.Fatalf("sibling keys corrupted after deleting special keys: %s", doc.String())
	}
}

func TestCleanJSONSchemaForGemini_SpecialPropertyKeysDoNotCorruptSiblings(t *testing.T) {
	specialKeys := []string{
		":sibling",
		"a|b",
		"a#b",
		"a@b",
		"[bracket]",
		"{brace}",
		"!bang",
	}

	t.Run("preserves_properties_and_required_and_strips_nested_extensions", func(t *testing.T) {
		schema := `{
			"type": "object",
			"properties": {
				"sibling": {"type": "string", "description": "canonical sibling"},
				":sibling": {"type": "integer", "x-custom": true},
				"a|b": {"type": "string", "x-custom": true},
				"a#b": {"type": "string", "x-custom": true},
				"a@b": {"type": "string", "x-custom": true},
				"[bracket]": {"type": "string", "x-custom": true},
				"{brace}": {"type": "string", "x-custom": true},
				"!bang": {"type": "string", "x-custom": true}
			},
			"required": ["sibling", ":sibling", "a|b", "a#b", "a@b", "[bracket]", "{brace}", "!bang"]
		}`

		cleaned := CleanJSONSchemaForGemini(schema)
		parsed := ojson.Parse(cleaned)
		props := parsed.Get("properties")

		if got := props.Get("sibling.type").String(); got != "string" {
			t.Fatalf("sibling.type = %q, want string; cleaned=%s", got, cleaned)
		}
		if got := props.Get("sibling.description").String(); got != "canonical sibling" {
			t.Fatalf("sibling.description = %q, want canonical sibling; cleaned=%s", got, cleaned)
		}

		for _, key := range specialKeys {
			prop := props.Get(EscapeOJSONSetPathKey(key))
			if !prop.Exists() {
				t.Fatalf("property %q missing after CleanJSONSchemaForGemini; cleaned=%s", key, cleaned)
			}
			if prop.Get("x-custom").Exists() {
				t.Fatalf("x-custom under property %q was not stripped; cleaned=%s", key, cleaned)
			}
		}

		reqSet := make(map[string]bool)
		for _, r := range parsed.Get("required").Array() {
			reqSet[r.String()] = true
		}
		for _, key := range append([]string{"sibling"}, specialKeys...) {
			if !reqSet[key] {
				t.Fatalf("required entry %q was dropped; cleaned=%s", key, cleaned)
			}
		}
	})

	t.Run("mergeAllOf_and_conditional_branches_preserve_special_keys_and_siblings", func(t *testing.T) {
		schema := `{
			"type": "object",
			"properties": {
				"sibling": {"type": "string", "description": "keep me"}
			},
			"allOf": [
				{
					"properties": {
						":sibling": {"type": "number"},
						"a|b": {"type": "string"},
						"a#b": {"type": "string"},
						"a@b": {"type": "string"},
						"[bracket]": {"type": "string"},
						"{brace}": {"type": "string"},
						"!bang": {"type": "string"}
					}
				}
			],
			"if": {"properties": {"sibling": {"const": "x"}}},
			"then": {
				"properties": {
					":thenKey": {"type": "boolean"}
				}
			}
		}`

		cleaned := CleanJSONSchemaForGemini(schema)
		parsed := ojson.Parse(cleaned)
		props := parsed.Get("properties")

		if got := props.Get("sibling.type").String(); got != "string" {
			t.Fatalf("sibling.type overwritten = %q, want string; cleaned=%s", got, cleaned)
		}
		if got := props.Get("sibling.description").String(); got != "keep me" {
			t.Fatalf("sibling.description overwritten = %q, want keep me; cleaned=%s", got, cleaned)
		}
		for _, key := range append(specialKeys, ":thenKey") {
			if !props.Get(EscapeOJSONSetPathKey(key)).Exists() {
				t.Fatalf("merged property %q missing; cleaned=%s", key, cleaned)
			}
		}
	})
}

func TestWalk_EscapesSpecialKeys(t *testing.T) {
	input := `{
		"properties": {
			"x": {"target": "keep"},
			":x": {"target": "remove"},
			"a|b": {"target": "remove"},
			"a#b": {"target": "remove"},
			"a@b": {"target": "remove"},
			"[arr]": {"target": "remove"},
			"{obj}": {"target": "remove"},
			"!bang": {"target": "remove"}
		}
	}`

	var paths []string
	Walk(ojson.Parse(input), "", "target", &paths)
	if len(paths) != 8 {
		t.Fatalf("Walk found %d paths (%v), want 8", len(paths), paths)
	}

	doc := ojson.NewDocString(input)
	for _, p := range paths {
		if p == "properties.x.target" {
			continue
		}
		if got := doc.Get(p).String(); got != "remove" {
			t.Fatalf("doc.Get(%q) = %q, want remove", p, got)
		}
		if err := doc.Delete(p); err != nil {
			t.Fatalf("doc.Delete(%q) error = %v", p, err)
		}
	}

	if got := doc.Get("properties.x.target").String(); got != "keep" {
		t.Fatalf("sibling properties.x.target corrupted = %q, want keep; doc=%s", got, doc.String())
	}
}

func TestEscapeOJSONSetObjectKey_NumericAndSpecialKeys(t *testing.T) {
	t.Run("creates_missing_parent_as_object_for_numeric_and_negative_one_keys", func(t *testing.T) {
		for _, key := range []string{"0", "100", "16777216", "-1", "", "a.100", ":type", ":100", "a|b", "[0]", "{a}", "!bang"} {
			doc := ojson.NewDocString(`{}`)
			if err := doc.SetRaw("container."+EscapeOJSONSetObjectKey(key), `"ok"`); err != nil {
				t.Fatalf("SetRaw for key %q failed: %v", key, err)
			}
			container := doc.Get("container")
			if !container.IsObject() {
				t.Fatalf("container for key %q is not an object (type=%v): %s", key, container.Type, doc.String())
			}
			if key == "" {
				m := container.Map()
				if got, ok := m[""]; !ok || got.String() != "ok" {
					t.Fatalf("empty key missing from container map: %s", doc.String())
				}
				continue
			}
			if got := container.Get(EscapeOJSONSetPathKey(key)).String(); got != "ok" {
				t.Fatalf("Get(%q) = %q, want ok; doc=%s", key, got, doc.String())
			}
		}
	})

	t.Run("does_not_overwrite_canonical_siblings_with_colon_or_dotted_keys", func(t *testing.T) {
		doc := ojson.NewDocString(`{"type":"image","a":{"100":"keep"}}`)
		for _, key := range []string{":type", "a.100"} {
			if err := doc.SetRaw(EscapeOJSONSetObjectKey(key), `"injected"`); err != nil {
				t.Fatalf("SetRaw(%q) error = %v", key, err)
			}
		}
		if got := doc.Get("type").String(); got != "image" {
			t.Fatalf("type overwritten = %q, want image; doc=%s", got, doc.String())
		}
		if got := doc.Get("a.100").String(); got != "keep" {
			t.Fatalf("a.100 overwritten = %q, want keep; doc=%s", got, doc.String())
		}
		if got := doc.Get(EscapeOJSONSetPathKey(":type")).String(); got != "injected" {
			t.Fatalf(":type missing = %q, want injected; doc=%s", got, doc.String())
		}
		if got := doc.Get(EscapeOJSONSetPathKey("a.100")).String(); got != "injected" {
			t.Fatalf("literal a.100 missing = %q, want injected; doc=%s", got, doc.String())
		}
	})
}

func TestCleanJSONSchemaForGemini_NumericPropertyKeysInBranches(t *testing.T) {
	t.Run("conditional_then_else_without_existing_properties", func(t *testing.T) {
		schema := `{
			"type": "object",
			"if": {"required": ["100"]},
			"then": {
				"properties": {
					"100": {"type": "string"},
					"16777216": {"type": "integer"},
					"-1": {"type": "boolean"}
				}
			},
			"else": {
				"properties": {
					"200": {"type": "number"}
				}
			}
		}`

		for _, tc := range []struct {
			name string
			fn   func(string) string
		}{
			{name: "CleanJSONSchemaForGemini", fn: CleanJSONSchemaForGemini},
			{name: "CleanJSONSchemaForGeminiJSONSchema", fn: CleanJSONSchemaForGeminiJSONSchema},
		} {
			t.Run(tc.name, func(t *testing.T) {
				cleaned := tc.fn(schema)
				parsed := ojson.Parse(cleaned)
				props := parsed.Get("properties")
				if !props.IsObject() {
					t.Fatalf("properties is not an object (type=%v): %s", props.Type, cleaned)
				}
				for key, wantType := range map[string]string{
					"100":      "string",
					"16777216": "integer",
					"-1":       "boolean",
					"200":      "number",
				} {
					if got := props.Get(EscapeOJSONSetPathKey(key) + ".type").String(); got != wantType {
						t.Fatalf("properties[%q].type = %q, want %q; cleaned=%s", key, got, wantType, cleaned)
					}
				}
			})
		}
	})

	t.Run("required_only_union_branches_with_numeric_keys", func(t *testing.T) {
		schema := `{
			"type": "object",
			"properties": {
				"100": {"type": "string"},
				"16777216": {"type": "integer"},
				"-1": {"type": "boolean"}
			},
			"oneOf": [
				{"required": ["100", "16777216"]},
				{"required": ["-1"]}
			]
		}`

		// Directly verify materializeRequiredOnlyBranch produces an object properties container.
		parentProps := ojson.Parse(schema).Get("properties")
		branch, ok := materializeRequiredOnlyBranch(ojson.Parse(`{"required":["100","16777216","-1"]}`), parentProps)
		if !ok {
			t.Fatalf("materializeRequiredOnlyBranch returned ok=false")
		}
		branchProps := branch.Get("properties")
		if !branchProps.IsObject() {
			t.Fatalf("materialized branch properties is not an object (type=%v): %s", branchProps.Type, branch.Raw)
		}
		for key, wantType := range map[string]string{
			"100":      "string",
			"16777216": "integer",
			"-1":       "boolean",
		} {
			if got := branchProps.Get(EscapeOJSONSetPathKey(key) + ".type").String(); got != wantType {
				t.Fatalf("branch.properties[%q].type = %q, want %q; branch=%s", key, got, wantType, branch.Raw)
			}
		}

		// Verify end-to-end cleaners keep properties as JSON objects with no padded arrays.
		for _, tc := range []struct {
			name string
			fn   func(string) string
		}{
			{name: "CleanJSONSchemaForGemini", fn: CleanJSONSchemaForGemini},
			{name: "CleanJSONSchemaForGeminiJSONSchema", fn: CleanJSONSchemaForGeminiJSONSchema},
		} {
			t.Run(tc.name, func(t *testing.T) {
				cleaned := tc.fn(schema)
				parsed := ojson.Parse(cleaned)
				props := parsed.Get("properties")
				if !props.IsObject() {
					t.Fatalf("root properties is not an object: %s", cleaned)
				}
				if got := props.Get("100.type").String(); got != "string" {
					t.Fatalf("properties[100].type = %q, want string; cleaned=%s", got, cleaned)
				}
				if got := props.Get("16777216.type").String(); got != "integer" {
					t.Fatalf("properties[16777216].type = %q, want integer; cleaned=%s", got, cleaned)
				}
				if got := props.Get("-1.type").String(); got != "boolean" {
					t.Fatalf("properties[-1].type = %q, want boolean; cleaned=%s", got, cleaned)
				}
			})
		}
	})
}

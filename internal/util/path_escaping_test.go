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

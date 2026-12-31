package gemini_test

import (
	"testing"

	"github.com/MoeForge/moego/ojson"
	"github.com/gemmux/cpa-translator/internal/registry"
	"github.com/gemmux/cpa-translator/internal/thinking"
	_ "github.com/gemmux/cpa-translator/internal/thinking/provider/gemini"
)

func TestApplier_AliasedGenerationConfigLiteralKeyEscaping(t *testing.T) {
	applier := thinking.GetProviderApplier("gemini")
	if applier == nil {
		t.Fatal("gemini provider applier is not registered")
	}

	modelInfo := &registry.ModelInfo{
		ID:   "gemini-2.5-pro",
		Type: "gemini",
		Thinking: &registry.ThinkingSupport{
			Min:            128,
			Max:            32768,
			DynamicAllowed: true,
		},
	}

	body := []byte(`{
		"generationConfig": {
			"maxOutputTokens": 4096,
			"thinkingConfig": {"includeThoughts": true, "thinkingBudget": 1024}
		},
		"generation_config": {
			":maxOutputTokens": 99999,
			":thinkingBudget": 88888,
			"max_output_tokens": 1234,
			"a|b": "pipe",
			"a#b": "hash",
			"a@b": "at",
			"[bracket]": "bracket",
			"{brace}": "brace",
			"!bang": "bang"
		}
	}`)

	out, errApply := applier.Apply(body, thinking.ThinkingConfig{Mode: thinking.ModeBudget, Budget: 2048}, modelInfo)
	if errApply != nil {
		t.Fatalf("Apply() error = %v", errApply)
	}
	if ojson.GetBytes(out, "generation_config").Exists() {
		t.Fatalf("expected generation_config to be deleted; body=%s", out)
	}

	// Canonical maxOutputTokens and thinkingConfig must not be overwritten by :maxOutputTokens or :thinkingBudget.
	if got := ojson.GetBytes(out, "generationConfig.maxOutputTokens").Int(); got != 4096 {
		t.Fatalf("maxOutputTokens = %d, want 4096; body=%s", got, out)
	}
	if got := ojson.GetBytes(out, "generationConfig.thinkingConfig.thinkingBudget").Int(); got != 2048 {
		t.Fatalf("thinkingBudget = %d, want 2048; body=%s", got, out)
	}

	gc := ojson.GetBytes(out, "generationConfig")
	wantLiteral := map[string]string{
		":maxOutputTokens": "99999",
		":thinkingBudget":  "88888",
		"a|b":              "pipe",
		"a#b":              "hash",
		"a@b":              "at",
		"[bracket]":        "bracket",
		"{brace}":          "brace",
		"!bang":            "bang",
	}
	gotMap := gc.Map()
	for key, want := range wantLiteral {
		val, ok := gotMap[key]
		if !ok {
			t.Errorf("literal key %q missing from generationConfig; body=%s", key, out)
			continue
		}
		if val.String() != want {
			t.Errorf("literal key %q = %q, want %q; body=%s", key, val.String(), want, out)
		}
	}
	if _, exists := gotMap["thinkingBudget"]; exists {
		t.Errorf("crafted :thinkingBudget leaked as canonical thinkingBudget; body=%s", out)
	}
}

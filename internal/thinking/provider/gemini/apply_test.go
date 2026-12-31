package gemini

import (
	"testing"

	"github.com/MoeForge/moego/ojson"
	"github.com/gemmux/cpa-translator/internal/registry"
	"github.com/gemmux/cpa-translator/internal/thinking"
)

func levelOnlyGeminiModel() *registry.ModelInfo {
	return &registry.ModelInfo{
		ID:   "gemini-3-level-only",
		Type: "gemini",
		Thinking: &registry.ThinkingSupport{
			Min:            0,
			Max:            0,
			ZeroAllowed:    true,
			DynamicAllowed: true,
			Levels:         []string{"minimal", "low", "medium", "high"},
		},
	}
}

func budgetOnlyGeminiModel() *registry.ModelInfo {
	return &registry.ModelInfo{
		ID:   "gemini-2.5-pro",
		Type: "gemini",
		Thinking: &registry.ThinkingSupport{
			Min:            128,
			Max:            32768,
			ZeroAllowed:    false,
			DynamicAllowed: true,
		},
	}
}

func TestApplier_AliasedGenerationConfigLiteralKeyEscaping(t *testing.T) {
	applier := NewApplier()
	modelInfo := budgetOnlyGeminiModel()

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

func hybridGeminiModel() *registry.ModelInfo {
	return &registry.ModelInfo{
		ID:   "gemini-3-pro",
		Type: "gemini",
		Thinking: &registry.ThinkingSupport{
			Min:            0,
			Max:            32768,
			ZeroAllowed:    true,
			DynamicAllowed: true,
			Levels:         []string{"minimal", "low", "medium", "high"},
		},
	}
}

func TestApplier_NonThinkingModelGuard(t *testing.T) {
	applier := NewApplier()
	model := &registry.ModelInfo{ID: "gemini-2.0-flash", Type: "gemini"}
	raw := `{"generationConfig":{"temperature":0.5}}`

	out, err := applier.Apply([]byte(raw), thinking.ThinkingConfig{Mode: thinking.ModeLevel, Level: thinking.LevelHigh}, model)
	if err != nil {
		t.Fatalf("Apply() error = %v", err)
	}
	if string(out) != raw {
		t.Fatalf("Apply() = %s, want unchanged %s", out, raw)
	}

	doc := ojson.NewDoc([]byte(raw))
	if err := applier.ApplyDoc(doc, thinking.ThinkingConfig{Mode: thinking.ModeBudget, Budget: 1024}, model); err != nil {
		t.Fatalf("ApplyDoc() error = %v", err)
	}
	if string(doc.Bytes()) != raw {
		t.Fatalf("ApplyDoc() = %s, want unchanged %s", doc.Bytes(), raw)
	}
}

func TestApplier_ModeAutoOnLevelOnlyModel(t *testing.T) {
	applier := NewApplier()
	model := levelOnlyGeminiModel()

	t.Run("clears_conflicting_fields_without_writing_thinkingBudget_minus_1", func(t *testing.T) {
		body := []byte(`{"generationConfig":{"temperature":0.3,"thinkingConfig":{"thinkingLevel":"high","thinkingBudget":2048},"thinking_config":{"thinking_budget":1024}},"generation_config":{"top_p":0.9,"thinking_config":{"thinking_level":"low"}}}`)
		out, err := applier.Apply(body, thinking.ThinkingConfig{Mode: thinking.ModeAuto, Budget: -1}, model)
		if err != nil {
			t.Fatalf("Apply() error = %v", err)
		}

		for _, absent := range []string{
			"generationConfig.thinkingConfig",
			"generationConfig.thinking_config",
			"generation_config",
		} {
			if got := ojson.GetBytes(out, absent); got.Exists() {
				t.Fatalf("expected %s to be absent, got %s; body=%s", absent, got.Raw, out)
			}
		}
		if temp := ojson.GetBytes(out, "generationConfig.temperature"); temp.Float() != 0.3 {
			t.Fatalf("temperature = %v, want 0.3; body=%s", temp.Raw, out)
		}
		if topP := ojson.GetBytes(out, "generationConfig.top_p"); topP.Float() != 0.9 {
			t.Fatalf("top_p = %v, want 0.9; body=%s", topP.Raw, out)
		}
	})

	t.Run("preserves_includeThoughts_without_writing_thinkingBudget", func(t *testing.T) {
		body := []byte(`{"generation_config":{"thinking_config":{"thinking_level":"high","include_thoughts":true}}}`)
		out, err := applier.Apply(body, thinking.ThinkingConfig{Mode: thinking.ModeAuto, Budget: -1}, model)
		if err != nil {
			t.Fatalf("Apply() error = %v", err)
		}
		if ojson.GetBytes(out, "generationConfig.thinkingConfig.thinkingBudget").Exists() {
			t.Fatalf("expected thinkingBudget to be omitted on level-only model; body=%s", out)
		}
		if ojson.GetBytes(out, "generationConfig.thinkingConfig.thinkingLevel").Exists() {
			t.Fatalf("expected stale thinkingLevel to be cleared on ModeAuto; body=%s", out)
		}
		if inc := ojson.GetBytes(out, "generationConfig.thinkingConfig.includeThoughts"); !inc.Exists() || !inc.Bool() {
			t.Fatalf("includeThoughts = %s, want true; body=%s", inc.Raw, out)
		}
	})
}

func TestApplier_ModeAutoOnBudgetAndHybridModels(t *testing.T) {
	applier := NewApplier()

	for _, tc := range []struct {
		name  string
		model *registry.ModelInfo
	}{
		{name: "budget_only", model: budgetOnlyGeminiModel()},
		{name: "hybrid", model: hybridGeminiModel()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := applier.Apply([]byte(`{}`), thinking.ThinkingConfig{Mode: thinking.ModeAuto, Budget: -1}, tc.model)
			if err != nil {
				t.Fatalf("Apply() error = %v", err)
			}
			if got := ojson.GetBytes(out, "generationConfig.thinkingConfig.thinkingBudget").Int(); got != -1 {
				t.Fatalf("thinkingBudget = %d, want -1; body=%s", got, out)
			}
		})
	}
}

func TestApplier_ApplyLevelFormat_OmitsInvalidLevels(t *testing.T) {
	applier := NewApplier()
	model := levelOnlyGeminiModel()

	tests := []struct {
		name       string
		body       string
		config     thinking.ThinkingConfig
		wantLevel  string
		wantConfig bool
		wantInc    *bool
	}{
		{
			name:       "mode_none_with_LevelNone_deletes_thinkingConfig",
			body:       `{"generationConfig":{"thinkingConfig":{"thinkingLevel":"high","includeThoughts":true}}}`,
			config:     thinking.ThinkingConfig{Mode: thinking.ModeNone, Level: thinking.LevelNone, Budget: 0},
			wantConfig: false,
		},
		{
			name:       "mode_none_with_uppercase_NONE_deletes_thinkingConfig",
			body:       `{"generationConfig":{"thinkingConfig":{"thinkingLevel":"high"}}}`,
			config:     thinking.ThinkingConfig{Mode: thinking.ModeNone, Level: thinking.ThinkingLevel("  NONE  "), Budget: 0},
			wantConfig: false,
		},
		{
			name:       "mode_none_with_empty_level_deletes_thinkingConfig",
			body:       `{"generationConfig":{"thinkingConfig":{"thinkingLevel":"high"}}}`,
			config:     thinking.ThinkingConfig{Mode: thinking.ModeNone, Level: "", Budget: 0},
			wantConfig: false,
		},
		{
			name:       "mode_none_with_fallback_level_sets_thinkingLevel",
			body:       `{"generationConfig":{"thinkingConfig":{"includeThoughts":true}}}`,
			config:     thinking.ThinkingConfig{Mode: thinking.ModeNone, Level: thinking.LevelLow, Budget: 0},
			wantLevel:  "low",
			wantConfig: true,
			wantInc:    boolPtr(true),
		},
		{
			name:       "mode_level_with_empty_level_omits_thinkingLevel",
			body:       `{"generationConfig":{"thinkingConfig":{"thinkingLevel":"high"}}}`,
			config:     thinking.ThinkingConfig{Mode: thinking.ModeLevel, Level: "   "},
			wantConfig: false,
		},
		{
			name:       "mode_level_with_LevelNone_omits_thinkingLevel_and_keeps_includeThoughts",
			body:       `{"generationConfig":{"thinkingConfig":{"thinkingLevel":"high","includeThoughts":false}}}`,
			config:     thinking.ThinkingConfig{Mode: thinking.ModeLevel, Level: thinking.LevelNone},
			wantLevel:  "",
			wantConfig: true,
			wantInc:    boolPtr(false),
		},
		{
			name:       "mode_level_with_valid_level_writes_thinkingLevel",
			body:       `{"generationConfig":{"thinkingConfig":{"thinkingBudget":1024,"includeThoughts":true}}}`,
			config:     thinking.ThinkingConfig{Mode: thinking.ModeLevel, Level: thinking.LevelMedium},
			wantLevel:  "medium",
			wantConfig: true,
			wantInc:    boolPtr(true),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out, err := applier.Apply([]byte(tc.body), tc.config, model)
			if err != nil {
				t.Fatalf("Apply() error = %v", err)
			}
			tcNode := ojson.GetBytes(out, "generationConfig.thinkingConfig")
			if tcNode.Exists() != tc.wantConfig {
				t.Fatalf("thinkingConfig exists = %v, want %v; body=%s", tcNode.Exists(), tc.wantConfig, out)
			}
			lvl := ojson.GetBytes(out, "generationConfig.thinkingConfig.thinkingLevel")
			if tc.wantLevel == "" {
				if lvl.Exists() {
					t.Fatalf("expected thinkingLevel to be omitted, got %s; body=%s", lvl.Raw, out)
				}
			} else if lvl.String() != tc.wantLevel {
				t.Fatalf("thinkingLevel = %q, want %q; body=%s", lvl.String(), tc.wantLevel, out)
			}
			if tc.wantInc != nil {
				inc := ojson.GetBytes(out, "generationConfig.thinkingConfig.includeThoughts")
				if !inc.Exists() || inc.Bool() != *tc.wantInc {
					t.Fatalf("includeThoughts = %s, want %v; body=%s", inc.Raw, *tc.wantInc, out)
				}
			}
		})
	}
}

func TestApplier_NonObjectContainersAndThinkingConfigReset(t *testing.T) {
	applier := NewApplier()
	levelModel := levelOnlyGeminiModel()
	budgetModel := budgetOnlyGeminiModel()

	for _, rawVal := range []string{`null`, `"bad"`, `123`, `[1,2]`} {
		t.Run("non_object_thinkingConfig_level_"+rawVal, func(t *testing.T) {
			body := []byte(`{"generationConfig":{"temperature":0.4,"thinkingConfig":` + rawVal + `}}`)
			out, err := applier.Apply(body, thinking.ThinkingConfig{Mode: thinking.ModeLevel, Level: thinking.LevelHigh}, levelModel)
			if err != nil {
				t.Fatalf("Apply() error = %v", err)
			}
			if got := ojson.GetBytes(out, "generationConfig.thinkingConfig.thinkingLevel").String(); got != "high" {
				t.Fatalf("thinkingLevel = %q, want high; body=%s", got, out)
			}
			if temp := ojson.GetBytes(out, "generationConfig.temperature"); temp.Float() != 0.4 {
				t.Fatalf("temperature = %v, want 0.4; body=%s", temp.Raw, out)
			}
		})

		t.Run("non_object_thinkingConfig_budget_"+rawVal, func(t *testing.T) {
			body := []byte(`{"generationConfig":{"thinkingConfig":` + rawVal + `}}`)
			out, err := applier.Apply(body, thinking.ThinkingConfig{Mode: thinking.ModeBudget, Budget: 2048}, budgetModel)
			if err != nil {
				t.Fatalf("Apply() error = %v", err)
			}
			if got := ojson.GetBytes(out, "generationConfig.thinkingConfig.thinkingBudget").Int(); got != 2048 {
				t.Fatalf("thinkingBudget = %d, want 2048; body=%s", got, out)
			}
		})

		t.Run("non_object_generationConfig_"+rawVal, func(t *testing.T) {
			body := []byte(`{"generationConfig":` + rawVal + `,"generation_config":{"temperature":0.8,"thinking_config":{"thinking_level":"low"}}}`)
			out, err := applier.Apply(body, thinking.ThinkingConfig{Mode: thinking.ModeLevel, Level: thinking.LevelLow}, levelModel)
			if err != nil {
				t.Fatalf("Apply() error = %v", err)
			}
			if ojson.GetBytes(out, "generation_config").Exists() {
				t.Fatalf("expected generation_config to be removed; body=%s", out)
			}
			if temp := ojson.GetBytes(out, "generationConfig.temperature"); temp.Float() != 0.8 {
				t.Fatalf("temperature = %v, want 0.8; body=%s", temp.Raw, out)
			}
			if got := ojson.GetBytes(out, "generationConfig.thinkingConfig.thinkingLevel").String(); got != "low" {
				t.Fatalf("thinkingLevel = %q, want low; body=%s", got, out)
			}
		})

		t.Run("non_object_generation_config_"+rawVal, func(t *testing.T) {
			body := []byte(`{"generation_config":` + rawVal + `}`)
			out, err := applier.Apply(body, thinking.ThinkingConfig{Mode: thinking.ModeLevel, Level: thinking.LevelMedium}, levelModel)
			if err != nil {
				t.Fatalf("Apply() error = %v", err)
			}
			if ojson.GetBytes(out, "generation_config").Exists() {
				t.Fatalf("expected non-object generation_config to be removed; body=%s", out)
			}
			if got := ojson.GetBytes(out, "generationConfig.thinkingConfig.thinkingLevel").String(); got != "medium" {
				t.Fatalf("thinkingLevel = %q, want medium; body=%s", got, out)
			}
		})
	}
}

func TestApplier_UserDefinedPreservesCustomLevelAndNilDoc(t *testing.T) {
	applier := NewApplier()
	if err := applier.ApplyDoc(nil, thinking.ThinkingConfig{Mode: thinking.ModeLevel, Level: thinking.LevelHigh}, levelOnlyGeminiModel()); err != nil {
		t.Fatalf("ApplyDoc(nil) error = %v", err)
	}

	userModel := &registry.ModelInfo{ID: "custom-gemini", Type: "gemini", UserDefined: true}
	out, err := applier.Apply([]byte(`{}`), thinking.ThinkingConfig{Mode: thinking.ModeLevel, Level: thinking.ThinkingLevel("VendorFast")}, userModel)
	if err != nil {
		t.Fatalf("Apply() error = %v", err)
	}
	if got := ojson.GetBytes(out, "generationConfig.thinkingConfig.thinkingLevel").String(); got != "VendorFast" {
		t.Fatalf("thinkingLevel = %q, want VendorFast; body=%s", got, out)
	}

	outNone, err := applier.Apply(out, thinking.ThinkingConfig{Mode: thinking.ModeNone, Level: thinking.LevelNone}, userModel)
	if err != nil {
		t.Fatalf("Apply(ModeNone, LevelNone) error = %v", err)
	}
	if ojson.GetBytes(outNone, "generationConfig.thinkingConfig").Exists() {
		t.Fatalf("expected thinkingConfig to be deleted for ModeNone with LevelNone; body=%s", outNone)
	}
}

func boolPtr(v bool) *bool {
	return &v
}

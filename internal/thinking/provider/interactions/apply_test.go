package interactions

import (
	"testing"

	"github.com/MoeForge/moego/ojson"
	"github.com/gemmux/cpa-translator/internal/registry"
	"github.com/gemmux/cpa-translator/internal/thinking"
)

func testInteractionsModel(levels ...string) *registry.ModelInfo {
	return &registry.ModelInfo{
		ID:   "gemini-3-pro",
		Type: "gemini",
		Thinking: &registry.ThinkingSupport{
			ZeroAllowed:    true,
			DynamicAllowed: true,
			Levels:         levels,
		},
	}
}

func TestApplier_NonThinkingModelGuard(t *testing.T) {
	applier := NewApplier()
	nonThinking := &registry.ModelInfo{ID: "gemini-2.0-flash", Type: "gemini"}
	raw := `{"generation_config":{"temperature":0.4},"generationConfig":{"topP":0.9}}`

	out, err := applier.Apply([]byte(raw), thinking.ThinkingConfig{Mode: thinking.ModeLevel, Level: thinking.LevelHigh}, nonThinking)
	if err != nil {
		t.Fatalf("Apply() error = %v", err)
	}
	if string(out) != raw {
		t.Fatalf("Apply() = %s, want unchanged %s", out, raw)
	}

	doc := ojson.NewDoc([]byte(raw))
	if err := applier.ApplyDoc(doc, thinking.ThinkingConfig{Mode: thinking.ModeLevel, Level: thinking.LevelHigh}, nonThinking); err != nil {
		t.Fatalf("ApplyDoc() error = %v", err)
	}
	if string(doc.Bytes()) != raw {
		t.Fatalf("ApplyDoc() = %s, want unchanged %s", doc.Bytes(), raw)
	}

	if err := applier.ApplyDoc(nil, thinking.ThinkingConfig{Mode: thinking.ModeLevel, Level: thinking.LevelHigh}, nonThinking); err != nil {
		t.Fatalf("ApplyDoc(nil) error = %v", err)
	}
}

func TestApplier_UserDefinedModelAppliesNormally(t *testing.T) {
	applier := NewApplier()
	userModel := &registry.ModelInfo{
		ID:          "custom-interactions-model",
		Type:        "gemini",
		UserDefined: true,
		Thinking: &registry.ThinkingSupport{
			Levels: []string{"low", "medium", "high"},
		},
	}

	out, err := applier.Apply([]byte(`{"generationConfig":{"temperature":0.5}}`), thinking.ThinkingConfig{Mode: thinking.ModeLevel, Level: thinking.LevelMinimal}, userModel)
	if err != nil {
		t.Fatalf("Apply() error = %v", err)
	}
	if got := ojson.GetBytes(out, "generation_config.thinking_level").String(); got != "low" {
		t.Fatalf("thinking_level = %q, want low; body=%s", got, out)
	}
	if ojson.GetBytes(out, "generationConfig").Exists() {
		t.Fatalf("expected generationConfig to be merged and removed; body=%s", out)
	}
	if temp := ojson.GetBytes(out, "generation_config.temperature"); temp.Float() != 0.5 {
		t.Fatalf("generation_config.temperature = %v, want 0.5; body=%s", temp.Raw, out)
	}
}

func TestNormalizeInteractionsLevel_ClampsToNearestSupported(t *testing.T) {
	tests := []struct {
		name      string
		level     string
		modelInfo *registry.ModelInfo
		want      string
	}{
		{
			name:      "minimal_clamps_to_low_not_high",
			level:     "minimal",
			modelInfo: testInteractionsModel("low", "medium", "high"),
			want:      "low",
		},
		{
			name:      "minimal_clamps_to_low_on_low_high_model",
			level:     "minimal",
			modelInfo: testInteractionsModel("low", "high"),
			want:      "low",
		},
		{
			name:      "medium_tie_prefers_lower_level",
			level:     "medium",
			modelInfo: testInteractionsModel("low", "high"),
			want:      "low",
		},
		{
			name:      "xhigh_clamps_to_high",
			level:     "xhigh",
			modelInfo: testInteractionsModel("low", "medium", "high"),
			want:      "high",
		},
		{
			name:      "max_clamps_to_high",
			level:     "max",
			modelInfo: testInteractionsModel("minimal", "low", "medium", "high"),
			want:      "high",
		},
		{
			name:      "exact_match_case_insensitive",
			level:     "MEDIUM",
			modelInfo: testInteractionsModel("low", "medium", "high"),
			want:      "medium",
		},
		{
			name:      "unknown_non_standard_level_omitted_not_escalated",
			level:     "turbo",
			modelInfo: testInteractionsModel("low", "medium", "high"),
			want:      "",
		},
		{
			name:      "none_and_auto_return_empty",
			level:     "none",
			modelInfo: testInteractionsModel("low", "high"),
			want:      "",
		},
		{
			name:      "nil_model_maps_xhigh_to_high",
			level:     "xhigh",
			modelInfo: nil,
			want:      "high",
		},
		{
			name:      "nil_model_passes_through_standard_level",
			level:     "minimal",
			modelInfo: nil,
			want:      "minimal",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeInteractionsLevel(tc.level, tc.modelInfo); got != tc.want {
				t.Fatalf("normalizeInteractionsLevel(%q) = %q, want %q", tc.level, got, tc.want)
			}
		})
	}
}

func TestApplier_ContainerNormalizationAndNonObjectGuards(t *testing.T) {
	applier := NewApplier()
	model := testInteractionsModel("low", "medium", "high")

	t.Run("merges_camelCase_siblings_with_canonical_precedence", func(t *testing.T) {
		body := []byte(`{"generation_config":{"temperature":0.2,"top_p":0.7,"thinking_level":"low"},"generationConfig":{"temperature":0.9,"topP":0.95,"maxOutputTokens":512,"thinkingLevel":"high","thinking_summaries":"auto"}}`)
		out, err := applier.Apply(body, thinking.ThinkingConfig{Mode: thinking.ModeLevel, Level: thinking.LevelHigh}, model)
		if err != nil {
			t.Fatalf("Apply() error = %v", err)
		}
		if ojson.GetBytes(out, "generationConfig").Exists() {
			t.Fatalf("expected duplicate generationConfig to be removed; body=%s", out)
		}
		if got := ojson.GetBytes(out, "generation_config.temperature").Float(); got != 0.2 {
			t.Fatalf("temperature = %v, want canonical 0.2; body=%s", got, out)
		}
		if got := ojson.GetBytes(out, "generation_config.top_p").Float(); got != 0.7 {
			t.Fatalf("top_p = %v, want canonical 0.7; body=%s", got, out)
		}
		if ojson.GetBytes(out, "generation_config.topP").Exists() {
			t.Fatalf("expected duplicate proto key topP to be skipped in favor of top_p; body=%s", out)
		}
		if got := ojson.GetBytes(out, "generation_config.maxOutputTokens").Int(); got != 512 {
			t.Fatalf("maxOutputTokens = %d, want 512; body=%s", got, out)
		}
		if got := ojson.GetBytes(out, "generation_config.thinking_level").String(); got != "high" {
			t.Fatalf("thinking_level = %q, want high; body=%s", got, out)
		}
		if got := ojson.GetBytes(out, "generation_config.thinking_summaries").String(); got != "auto" {
			t.Fatalf("thinking_summaries = %q, want auto; body=%s", got, out)
		}
	})

	for _, rawVal := range []string{`null`, `"bad"`, `123`, `[1,2]`} {
		t.Run("non_object_generation_config_"+rawVal, func(t *testing.T) {
			body := []byte(`{"generation_config":` + rawVal + `,"generationConfig":{"temperature":0.6,"thinking_config":{"include_thoughts":true}}}`)
			out, err := applier.Apply(body, thinking.ThinkingConfig{Mode: thinking.ModeLevel, Level: thinking.LevelLow}, model)
			if err != nil {
				t.Fatalf("Apply() error = %v", err)
			}
			if ojson.GetBytes(out, "generationConfig").Exists() {
				t.Fatalf("expected generationConfig to be removed; body=%s", out)
			}
			if got := ojson.GetBytes(out, "generation_config.temperature").Float(); got != 0.6 {
				t.Fatalf("temperature = %v, want 0.6; body=%s", got, out)
			}
			if got := ojson.GetBytes(out, "generation_config.thinking_level").String(); got != "low" {
				t.Fatalf("thinking_level = %q, want low; body=%s", got, out)
			}
			if got := ojson.GetBytes(out, "generation_config.thinking_summaries").String(); got != "auto" {
				t.Fatalf("thinking_summaries = %q, want auto; body=%s", got, out)
			}
		})

		t.Run("non_object_generationConfig_"+rawVal, func(t *testing.T) {
			body := []byte(`{"generationConfig":` + rawVal + `}`)
			out, err := applier.Apply(body, thinking.ThinkingConfig{Mode: thinking.ModeLevel, Level: thinking.LevelMedium}, model)
			if err != nil {
				t.Fatalf("Apply() error = %v", err)
			}
			if ojson.GetBytes(out, "generationConfig").Exists() {
				t.Fatalf("expected non-object generationConfig to be removed; body=%s", out)
			}
			if got := ojson.GetBytes(out, "generation_config.thinking_level").String(); got != "medium" {
				t.Fatalf("thinking_level = %q, want medium; body=%s", got, out)
			}
		})
	}
}

func TestApplier_ModeNoneOmitsThinkingSummariesOnLevelNone(t *testing.T) {
	applier := NewApplier()
	model := testInteractionsModel("low", "medium", "high")

	for _, tc := range []struct {
		name   string
		body   string
		config thinking.ThinkingConfig
	}{
		{
			name:   "level_none_with_prior_thinking_summaries",
			body:   `{"generation_config":{"temperature":0.5,"thinking_level":"high","thinking_summaries":"auto"}}`,
			config: thinking.ThinkingConfig{Mode: thinking.ModeNone, Level: thinking.LevelNone},
		},
		{
			name:   "uppercase_none_with_prior_include_thoughts",
			body:   `{"generationConfig":{"temperature":0.5,"thinking_config":{"thinking_level":"high","include_thoughts":true}}}`,
			config: thinking.ThinkingConfig{Mode: thinking.ModeNone, Level: thinking.ThinkingLevel("  NONE  ")},
		},
		{
			name:   "empty_level_with_prior_thinking_summaries",
			body:   `{"generation_config":{"thinking_summaries":"auto","thinking_level":"low"}}`,
			config: thinking.ThinkingConfig{Mode: thinking.ModeNone, Level: ""},
		},
		{
			name:   "whitespace_level_with_prior_thinking_summaries",
			body:   `{"generation_config":{"thinking_summaries":"none"}}`,
			config: thinking.ThinkingConfig{Mode: thinking.ModeNone, Level: "   "},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := applier.Apply([]byte(tc.body), tc.config, model)
			if err != nil {
				t.Fatalf("Apply() error = %v", err)
			}
			if ojson.GetBytes(out, "generation_config.thinking_level").Exists() {
				t.Fatalf("expected thinking_level to be omitted; body=%s", out)
			}
			if ojson.GetBytes(out, "generation_config.thinking_summaries").Exists() {
				t.Fatalf("expected thinking_summaries to be omitted on disabled ModeNone; body=%s", out)
			}
			if ojson.GetBytes(out, "generationConfig").Exists() {
				t.Fatalf("expected generationConfig to be removed; body=%s", out)
			}
		})
	}

	t.Run("mode_none_with_fallback_level_preserves_summaries", func(t *testing.T) {
		body := []byte(`{"generation_config":{"thinking_summaries":"auto","thinking_level":"high"}}`)
		out, err := applier.Apply(body, thinking.ThinkingConfig{Mode: thinking.ModeNone, Level: thinking.LevelLow}, model)
		if err != nil {
			t.Fatalf("Apply() error = %v", err)
		}
		if got := ojson.GetBytes(out, "generation_config.thinking_level").String(); got != "low" {
			t.Fatalf("thinking_level = %q, want low; body=%s", got, out)
		}
		if got := ojson.GetBytes(out, "generation_config.thinking_summaries").String(); got != "auto" {
			t.Fatalf("thinking_summaries = %q, want auto; body=%s", got, out)
		}
	})
}

func TestApplier_ModeAutoAndModeBudget(t *testing.T) {
	applier := NewApplier()
	model := testInteractionsModel("low", "medium", "high")

	t.Run("mode_auto_clears_level_and_preserves_summaries", func(t *testing.T) {
		body := []byte(`{"generation_config":{"thinking_level":"high","thinking_summaries":"auto"}}`)
		out, err := applier.Apply(body, thinking.ThinkingConfig{Mode: thinking.ModeAuto, Budget: -1}, model)
		if err != nil {
			t.Fatalf("Apply() error = %v", err)
		}
		if ojson.GetBytes(out, "generation_config.thinking_level").Exists() {
			t.Fatalf("expected thinking_level to be cleared on ModeAuto; body=%s", out)
		}
		if got := ojson.GetBytes(out, "generation_config.thinking_summaries").String(); got != "auto" {
			t.Fatalf("thinking_summaries = %q, want auto; body=%s", got, out)
		}
	})

	t.Run("mode_budget_converts_and_clamps_level", func(t *testing.T) {
		body := []byte(`{"generationConfig":{"thinking_config":{"include_thoughts":false}}}`)
		out, err := applier.Apply(body, thinking.ThinkingConfig{Mode: thinking.ModeBudget, Budget: 512}, model)
		if err != nil {
			t.Fatalf("Apply() error = %v", err)
		}
		if got := ojson.GetBytes(out, "generation_config.thinking_level").String(); got != "low" {
			t.Fatalf("thinking_level = %q, want low (clamped from minimal); body=%s", got, out)
		}
		if got := ojson.GetBytes(out, "generation_config.thinking_summaries").String(); got != "none" {
			t.Fatalf("thinking_summaries = %q, want none; body=%s", got, out)
		}
	})
}

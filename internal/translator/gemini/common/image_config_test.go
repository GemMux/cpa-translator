package common

import (
	"testing"

	"github.com/MoeForge/moego/ojson"
	"github.com/gemmux/cpa-translator/internal/util"
)

func TestApplyOpenAIImageConfigToGeminiDoc_NumericAndCraftedKeys(t *testing.T) {
	t.Run("numeric_extra_keys_create_objects_not_arrays", func(t *testing.T) {
		doc := ojson.NewDocString(`{}`)
		imgCfg := ojson.Parse(`{
			"100": "a",
			"16777216": "b",
			"-1": "c",
			"image_output_options": {
				"100": "x",
				"16777216": "y",
				"-1": "z"
			}
		}`)

		ApplyOpenAIImageConfigToGeminiDoc(doc, "generationConfig.imageConfig", imgCfg, "gemini-nano-banana-3")

		parsed := ojson.Parse(doc.String())
		cfg := parsed.Get("generationConfig.imageConfig")
		if !cfg.IsObject() {
			t.Fatalf("imageConfig is not an object (type=%v): %s", cfg.Type, doc.String())
		}
		for key, want := range map[string]string{"100": "a", "16777216": "b", "-1": "c"} {
			if got := cfg.Get(util.EscapeOJSONSetPathKey(key)).String(); got != want {
				t.Fatalf("imageConfig[%q] = %q, want %q; doc=%s", key, got, want, doc.String())
			}
		}

		opts := cfg.Get("imageOutputOptions")
		if !opts.IsObject() {
			t.Fatalf("imageOutputOptions is not an object (type=%v): %s", opts.Type, doc.String())
		}
		for key, want := range map[string]string{"100": "x", "16777216": "y", "-1": "z"} {
			if got := opts.Get(util.EscapeOJSONSetPathKey(key)).String(); got != want {
				t.Fatalf("imageOutputOptions[%q] = %q, want %q; doc=%s", key, got, want, doc.String())
			}
		}
	})

	t.Run("dotted_colon_and_underscore_keys_cannot_overwrite_normalized_fields", func(t *testing.T) {
		doc := ojson.NewDocString(`{}`)
		imgCfg := ojson.Parse(`{
			"aspect_ratio": "16:9",
			"image_size": "2k",
			"background": "opaque",
			"task": "upscale",
			"output_format": "webp",
			":aspectRatio": "1:1",
			":imageSize": "1K",
			":background": "TRANSPARENT",
			":task": "SVG_LAYERING",
			"_aspect_ratio": "4:3",
			"image__size": "4K",
			"_background": "AUTO",
			"_task": "OTHER",
			"_image_output_options": {"mimeType": "text/plain"},
			"imageOutputOptions.mimeType": "image/gif",
			"image_output_options.mime_type": "image/jpeg",
			"a.100": "literal",
			"image_output_options": {
				":mimeType": "text/plain",
				"_mime_type": 123,
				"b.100": "opt_literal"
			}
		}`)

		ApplyOpenAIImageConfigToGeminiDoc(doc, "generationConfig.imageConfig", imgCfg, "gemini-nano-banana-3")

		parsed := ojson.Parse(doc.String())
		cfg := parsed.Get("generationConfig.imageConfig")
		if got := cfg.Get("aspectRatio").String(); got != "16:9" {
			t.Fatalf("aspectRatio = %q, want 16:9; doc=%s", got, doc.String())
		}
		if got := cfg.Get("imageSize").String(); got != "2K" {
			t.Fatalf("imageSize = %q, want 2K; doc=%s", got, doc.String())
		}
		if got := cfg.Get("background").String(); got != "OPAQUE" {
			t.Fatalf("background = %q, want OPAQUE; doc=%s", got, doc.String())
		}
		if got := cfg.Get("task").String(); got != "UPSCALE" {
			t.Fatalf("task = %q, want UPSCALE; doc=%s", got, doc.String())
		}
		if got := cfg.Get("imageOutputOptions.mimeType").String(); got != "image/webp" {
			t.Fatalf("imageOutputOptions.mimeType = %q, want image/webp; doc=%s", got, doc.String())
		}
		if cfg.Get("a").Exists() {
			t.Fatalf("dotted key a.100 unexpectedly created nested container 'a'; doc=%s", doc.String())
		}
		if got := cfg.Get(util.EscapeOJSONSetPathKey("a.100")).String(); got != "literal" {
			t.Fatalf("literal key a.100 = %q, want literal; doc=%s", got, doc.String())
		}
		if cfg.Get("imageOutputOptions.b").Exists() {
			t.Fatalf("dotted key b.100 unexpectedly created nested container 'b'; doc=%s", doc.String())
		}
		if got := cfg.Get("imageOutputOptions." + util.EscapeOJSONSetPathKey("b.100")).String(); got != "opt_literal" {
			t.Fatalf("literal key b.100 = %q, want opt_literal; doc=%s", got, doc.String())
		}
	})
}

func TestApplyOpenAIImageGenerationToolToGeminiDoc_NumericAndCraftedKeys(t *testing.T) {
	doc := ojson.NewDocString(`{}`)
	tool := ojson.Parse(`{
		"type": "image_generation",
		"aspect_ratio": "3:2",
		"size": "2K",
		"background": "transparent",
		"task": "svg_layering",
		"output_format": "png",
		"image_config": {
			"100": "nested_num",
			"16777216": "huge_num",
			"-1": "neg_one",
			":aspectRatio": "1:1",
			":imageSize": "1K",
			":background": "OPAQUE",
			":task": "UPSCALE",
			"imageOutputOptions.mimeType": "text/plain",
			"a.100": "literal_nested"
		}
	}`)

	ApplyOpenAIImageGenerationToolToGeminiDoc(doc, "generationConfig.imageConfig", tool, "gemini-nano-banana-3")

	parsed := ojson.Parse(doc.String())
	cfg := parsed.Get("generationConfig.imageConfig")
	if !cfg.IsObject() {
		t.Fatalf("imageConfig is not an object (type=%v): %s", cfg.Type, doc.String())
	}
	if got := cfg.Get("aspectRatio").String(); got != "3:2" {
		t.Fatalf("aspectRatio = %q, want 3:2; doc=%s", got, doc.String())
	}
	if got := cfg.Get("imageSize").String(); got != "2K" {
		t.Fatalf("imageSize = %q, want 2K; doc=%s", got, doc.String())
	}
	if got := cfg.Get("background").String(); got != "TRANSPARENT" {
		t.Fatalf("background = %q, want TRANSPARENT; doc=%s", got, doc.String())
	}
	if got := cfg.Get("task").String(); got != "SVG_LAYERING" {
		t.Fatalf("task = %q, want SVG_LAYERING; doc=%s", got, doc.String())
	}
	if got := cfg.Get("imageOutputOptions.mimeType").String(); got != "image/png" {
		t.Fatalf("imageOutputOptions.mimeType = %q, want image/png; doc=%s", got, doc.String())
	}
	for key, want := range map[string]string{
		"100":      "nested_num",
		"16777216": "huge_num",
		"-1":       "neg_one",
		"a.100":    "literal_nested",
	} {
		if got := cfg.Get(util.EscapeOJSONSetPathKey(key)).String(); got != want {
			t.Fatalf("imageConfig[%q] = %q, want %q; doc=%s", key, got, want, doc.String())
		}
	}
	if cfg.Get("a").Exists() {
		t.Fatalf("dotted key a.100 unexpectedly created nested container 'a'; doc=%s", doc.String())
	}
}

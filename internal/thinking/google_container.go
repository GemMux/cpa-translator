package thinking

import (
	"strings"

	"github.com/MoeForge/moego/ojson"
	"github.com/gemmux/cpa-translator/internal/util"
)

// NormalizeGoogleGenerationContainerDoc normalizes canonical and alias Google
// generation config containers (generationConfig / generation_config) in doc.
//
// It resets non-object canonical container values (and any non-object nested
// object paths under canonical, such as "thinkingConfig") to "{}", merges
// non-ignored sibling fields from alias into canonical while preserving
// canonical precedence for equivalent proto keys (case- and underscore-insensitive),
// and deletes alias once merging succeeds.
func NormalizeGoogleGenerationContainerDoc(
	doc *ojson.Doc,
	canonical string,
	alias string,
	ignoredProtoKeys map[string]struct{},
	nestedObjects ...string,
) {
	if doc == nil || canonical == "" {
		return
	}

	if current := doc.Get(canonical); current.Exists() && !current.IsObject() {
		_ = doc.SetRaw(canonical, "{}")
	}

	for _, nested := range nestedObjects {
		if nested == "" {
			continue
		}
		nestedPath := canonical + "." + nested
		if nestedVal := doc.Get(nestedPath); nestedVal.Exists() && !nestedVal.IsObject() {
			_ = doc.SetRaw(nestedPath, "{}")
		}
	}

	if alias == "" || alias == canonical {
		return
	}

	aliasVal := doc.Get(alias)
	if !aliasVal.Exists() {
		return
	}

	mergeFailed := false
	if aliasVal.IsObject() {
		// Keep non-thinking siblings in the single canonical container and prefer
		// canonical fields when both spellings supply the same proto field.
		protoKey := func(key string) string {
			return strings.ReplaceAll(strings.ToLower(key), "_", "")
		}
		seen := make(map[string]struct{})
		canonicalReady := false
		if current := doc.Get(canonical); current.IsObject() {
			canonicalReady = true
			current.ForEach(func(key, _ ojson.Result) bool {
				seen[protoKey(key.String())] = struct{}{}
				return true
			})
		}
		ensureCanonicalObject := func() bool {
			if canonicalReady {
				return true
			}
			if errSet := doc.SetRaw(canonical, "{}"); errSet != nil {
				return false
			}
			canonicalReady = true
			return true
		}
		aliasVal.ForEach(func(key, value ojson.Result) bool {
			normalized := protoKey(key.String())
			if _, ignored := ignoredProtoKeys[normalized]; ignored {
				return true
			}
			if _, duplicate := seen[normalized]; duplicate {
				return true
			}
			if !ensureCanonicalObject() {
				mergeFailed = true
				return true
			}
			if errSet := doc.SetRaw(canonical+"."+util.EscapeOJSONSetPathKey(key.String()), value.Raw); errSet != nil {
				mergeFailed = true
				return true
			}
			seen[normalized] = struct{}{}
			return true
		})
	}
	if !mergeFailed {
		_ = util.DeleteJSONDocIfExists(doc, alias)
	}
}

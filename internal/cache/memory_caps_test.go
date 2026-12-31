package cache

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAntigravityReasoningReplayCacheAggregateByteCap(t *testing.T) {
	ClearAntigravityReasoningReplayCache()
	prevMax := antigravityReasoningReplayCacheMaxTotalBytes
	t.Cleanup(func() {
		antigravityReasoningReplayCacheMaxTotalBytes = prevMax
		ClearAntigravityReasoningReplayCache()
	})

	item1 := antigravityReplayTestItem("sig-1-" + strings.Repeat("a", 80))
	item2 := antigravityReplayTestItem("sig-2-" + strings.Repeat("b", 80))
	item3 := antigravityReplayTestItem("sig-3-" + strings.Repeat("c", 80))
	norm1, ok := normalizeAntigravityReasoningReplayItems([][]byte{item1})
	if !ok {
		t.Fatal("failed to normalize item1")
	}
	entrySize := antigravityReasoningReplayEntryBytes(norm1)
	// Allow 2 entries by aggregate bytes, evicting oldest on the 3rd.
	antigravityReasoningReplayCacheMaxTotalBytes = entrySize * 2

	if !CacheAntigravityReasoningReplayItems("gemini-3-pro", "sess-1", [][]byte{item1}) {
		t.Fatal("store sess-1 failed")
	}
	if !CacheAntigravityReasoningReplayItems("gemini-3-pro", "sess-2", [][]byte{item2}) {
		t.Fatal("store sess-2 failed")
	}
	if !CacheAntigravityReasoningReplayItems("gemini-3-pro", "sess-3", [][]byte{item3}) {
		t.Fatal("store sess-3 failed")
	}

	if _, found := GetAntigravityReasoningReplayItems("gemini-3-pro", "sess-1"); found {
		t.Fatal("expected oldest sess-1 to be evicted under MaxTotalBytes")
	}
	if _, found := GetAntigravityReasoningReplayItems("gemini-3-pro", "sess-2"); !found {
		t.Fatal("expected sess-2 to remain cached")
	}
	if _, found := GetAntigravityReasoningReplayItems("gemini-3-pro", "sess-3"); !found {
		t.Fatal("expected newest sess-3 to remain cached")
	}

	antigravityReasoningReplayMu.Lock()
	totalBytes := antigravityReasoningReplayTotalBytes
	antigravityReasoningReplayMu.Unlock()
	if totalBytes > antigravityReasoningReplayCacheMaxTotalBytes {
		t.Fatalf("antigravityReasoningReplayTotalBytes = %d, exceeds cap %d", totalBytes, antigravityReasoningReplayCacheMaxTotalBytes)
	}

	// Overwrite and tombstone must keep byte accounting accurate.
	if !CacheAntigravityReasoningReplayItems("gemini-3-pro", "sess-3", [][]byte{item3}) {
		t.Fatal("overwrite sess-3 failed")
	}
	DeleteAntigravityReasoningReplayItem("gemini-3-pro", "sess-2")
	DeleteAntigravityReasoningReplayItem("gemini-3-pro", "sess-3")
	antigravityReasoningReplayMu.Lock()
	afterDelete := antigravityReasoningReplayTotalBytes
	antigravityReasoningReplayMu.Unlock()
	if afterDelete != 0 {
		t.Fatalf("totalBytes after deleting all entries = %d, want 0", afterDelete)
	}
}

func TestCodexReasoningReplayCacheAggregateByteCap(t *testing.T) {
	ClearCodexReasoningReplayCache()
	prevMax := codexReasoningReplayCacheMaxTotalBytes
	t.Cleanup(func() {
		codexReasoningReplayCacheMaxTotalBytes = prevMax
		ClearCodexReasoningReplayCache()
	})

	item1 := validCodexReasoningReplayItemForTest(1)
	item2 := validCodexReasoningReplayItemForTest(2)
	item3 := validCodexReasoningReplayItemForTest(3)
	norm1, ok := normalizeCodexReasoningReplayItems([][]byte{item1})
	if !ok {
		t.Fatal("failed to normalize codex item1")
	}
	entrySize := codexReasoningReplayEntryBytes(norm1)
	codexReasoningReplayCacheMaxTotalBytes = entrySize * 2

	if !CacheCodexReasoningReplayItems("gpt-5", "sess-1", [][]byte{item1}) {
		t.Fatal("store sess-1 failed")
	}
	if !CacheCodexReasoningReplayItems("gpt-5", "sess-2", [][]byte{item2}) {
		t.Fatal("store sess-2 failed")
	}
	if !CacheCodexReasoningReplayItems("gpt-5", "sess-3", [][]byte{item3}) {
		t.Fatal("store sess-3 failed")
	}

	if _, found := GetCodexReasoningReplayItems("gpt-5", "sess-1"); found {
		t.Fatal("expected oldest sess-1 to be evicted under MaxTotalBytes")
	}
	if _, found := GetCodexReasoningReplayItems("gpt-5", "sess-2"); !found {
		t.Fatal("expected sess-2 to remain cached")
	}
	if _, found := GetCodexReasoningReplayItems("gpt-5", "sess-3"); !found {
		t.Fatal("expected newest sess-3 to remain cached")
	}

	codexReasoningReplayMu.Lock()
	totalBytes := codexReasoningReplayTotalBytes
	codexReasoningReplayMu.Unlock()
	if totalBytes > codexReasoningReplayCacheMaxTotalBytes {
		t.Fatalf("codexReasoningReplayTotalBytes = %d, exceeds cap %d", totalBytes, codexReasoningReplayCacheMaxTotalBytes)
	}

	DeleteCodexReasoningReplayItem("gpt-5", "sess-2")
	DeleteCodexReasoningReplayItem("gpt-5", "sess-3")
	codexReasoningReplayMu.Lock()
	afterDelete := codexReasoningReplayTotalBytes
	codexReasoningReplayMu.Unlock()
	if afterDelete != 0 {
		t.Fatalf("totalBytes after deleting all entries = %d, want 0", afterDelete)
	}
}

func TestXAIReasoningReplayCachePerEntryAndAggregateByteCaps(t *testing.T) {
	ClearXAIReasoningReplayCache()
	prevEntryMax := xaiReasoningReplayCacheMaxBytesPerEntry
	prevTotalMax := xaiReasoningReplayCacheMaxTotalBytes
	t.Cleanup(func() {
		xaiReasoningReplayCacheMaxBytesPerEntry = prevEntryMax
		xaiReasoningReplayCacheMaxTotalBytes = prevTotalMax
		ClearXAIReasoningReplayCache()
	})

	grokEnc := validGrokEncryptedContentForReplayCacheTest()
	makeReasoning := func() []byte {
		return []byte(`{"type":"reasoning","encrypted_content":"` + grokEnc + `"}`)
	}
	item1 := makeReasoning()
	item2 := makeReasoning()
	item3 := makeReasoning()
	norm1, ok := normalizeXAIReasoningReplayItems([][]byte{item1})
	if !ok {
		t.Fatal("failed to normalize xAI item1")
	}
	entrySize := xaiReasoningReplayEntryBytes(norm1)

	// Per-entry cap rejects oversized entries.
	xaiReasoningReplayCacheMaxBytesPerEntry = entrySize + 10
	oversizedMsg := []byte(`{"type":"message","role":"assistant","content":[{"type":"output_text","text":"` + strings.Repeat("x", 64) + `"}]}`)
	if CacheXAIReasoningReplayItems("grok-4", "oversized", [][]byte{item1, oversizedMsg}) {
		t.Fatal("expected oversized xAI entry to be rejected by per-entry byte cap")
	}

	// Aggregate cap evicts oldest entry.
	xaiReasoningReplayCacheMaxBytesPerEntry = prevEntryMax
	xaiReasoningReplayCacheMaxTotalBytes = entrySize * 2

	if !CacheXAIReasoningReplayItems("grok-4", "sess-1", [][]byte{item1}) {
		t.Fatal("store sess-1 failed")
	}
	if !CacheXAIReasoningReplayItems("grok-4", "sess-2", [][]byte{item2}) {
		t.Fatal("store sess-2 failed")
	}
	if !CacheXAIReasoningReplayItems("grok-4", "sess-3", [][]byte{item3}) {
		t.Fatal("store sess-3 failed")
	}

	if _, found := GetXAIReasoningReplayItems("grok-4", "sess-1"); found {
		t.Fatal("expected oldest sess-1 to be evicted under MaxTotalBytes")
	}
	if _, found := GetXAIReasoningReplayItems("grok-4", "sess-2"); !found {
		t.Fatal("expected sess-2 to remain cached")
	}
	if _, found := GetXAIReasoningReplayItems("grok-4", "sess-3"); !found {
		t.Fatal("expected newest sess-3 to remain cached")
	}

	xaiReasoningReplayMu.Lock()
	totalBytes := xaiReasoningReplayTotalBytes
	xaiReasoningReplayMu.Unlock()
	if totalBytes > xaiReasoningReplayCacheMaxTotalBytes {
		t.Fatalf("xaiReasoningReplayTotalBytes = %d, exceeds cap %d", totalBytes, xaiReasoningReplayCacheMaxTotalBytes)
	}

	DeleteXAIReasoningReplayItem("grok-4", "sess-2")
	DeleteXAIReasoningReplayItem("grok-4", "sess-3")
	xaiReasoningReplayMu.Lock()
	afterDelete := xaiReasoningReplayTotalBytes
	xaiReasoningReplayMu.Unlock()
	if afterDelete != 0 {
		t.Fatalf("totalBytes after deleting all entries = %d, want 0", afterDelete)
	}
}

func TestClaudeWebSearchResultCachePerEntryAndAggregateByteCaps(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	useClaudeWebSearchResultClock(t, &now)

	prevEntryMax := claudeWebSearchResultMaxBytesPerEntry
	prevTotalMax := claudeWebSearchResultMaxTotalBytes
	t.Cleanup(func() {
		claudeWebSearchResultMaxBytesPerEntry = prevEntryMax
		claudeWebSearchResultMaxTotalBytes = prevTotalMax
	})

	claudeWebSearchResultMaxBytesPerEntry = 128
	claudeWebSearchResultMaxTotalBytes = 200

	// Per-entry cap rejects payloads > maxBytesPerEntry.
	if CacheClaudeWebSearchResultBestEffort(context.Background(), "sess", "tool-big", bytes.Repeat([]byte("a"), 129), time.Hour, 100) {
		t.Fatal("expected oversized web search result to be rejected")
	}

	payload1 := bytes.Repeat([]byte("1"), 100)
	payload2 := bytes.Repeat([]byte("2"), 100)
	payload3 := bytes.Repeat([]byte("3"), 100)

	if !CacheClaudeWebSearchResultBestEffort(context.Background(), "sess", "tool-1", payload1, time.Hour, 100) {
		t.Fatal("store tool-1 failed")
	}
	if !CacheClaudeWebSearchResultBestEffort(context.Background(), "sess", "tool-2", payload2, time.Hour, 100) {
		t.Fatal("store tool-2 failed")
	}
	// Touch tool-1 so tool-2 becomes LRU.
	if got, ok := GetClaudeWebSearchResult("sess", "tool-1"); !ok || !bytes.Equal(got, payload1) {
		t.Fatalf("Get(tool-1) = %v, want hit", ok)
	}
	// Inserting tool-3 crosses 200 bytes and must evict LRU (tool-2).
	if !CacheClaudeWebSearchResultBestEffort(context.Background(), "sess", "tool-3", payload3, time.Hour, 100) {
		t.Fatal("store tool-3 failed")
	}

	if _, ok := GetClaudeWebSearchResult("sess", "tool-2"); ok {
		t.Fatal("expected LRU tool-2 to be evicted under MaxTotalBytes")
	}
	if _, ok := GetClaudeWebSearchResult("sess", "tool-1"); !ok {
		t.Fatal("expected recently accessed tool-1 to remain cached")
	}
	if _, ok := GetClaudeWebSearchResult("sess", "tool-3"); !ok {
		t.Fatal("expected newest tool-3 to remain cached")
	}

	claudeWebSearchResultMu.Lock()
	totalBytes := claudeWebSearchResultTotalBytes
	claudeWebSearchResultMu.Unlock()
	if totalBytes != 200 {
		t.Fatalf("claudeWebSearchResultTotalBytes = %d, want 200", totalBytes)
	}

	// Expiry purge must decrement totalBytes to 0.
	now = now.Add(2 * time.Hour)
	purgeExpiredClaudeWebSearchResultCache(now)
	claudeWebSearchResultMu.Lock()
	afterPurge := claudeWebSearchResultTotalBytes
	claudeWebSearchResultMu.Unlock()
	if afterPurge != 0 {
		t.Fatalf("totalBytes after expiry purge = %d, want 0", afterPurge)
	}
}

func TestSignatureCacheOuterBucketLRUEviction(t *testing.T) {
	useFakeSignatureKVClient(t, newFakeSignatureKVClient(), false, nil)
	prevMaxGroups := signatureCacheMaxGroups
	signatureCacheMaxGroups = 3
	ClearSignatureCache("")
	t.Cleanup(func() {
		signatureCacheMaxGroups = prevMaxGroups
		ClearSignatureCache("")
	})

	sig := "outerBucketSig123456789012345678901234567890123456789012"

	// Use unrecognized model names (which pass through GetModelGroup verbatim)
	// and distinct scopes to exercise outer bucket eviction.
	CacheSignature("custom-model-1", "text-1", sig)
	CacheSignature("custom-model-2", "text-2", sig)
	CacheSignature("custom-model-3", "text-3", sig)

	// Touch custom-model-1 so custom-model-2 becomes the LRU outer bucket.
	if got := GetCachedSignature("custom-model-1", "text-1"); got != sig {
		t.Fatalf("GetCachedSignature(custom-model-1) = %q, want %q", got, sig)
	}

	// Adding a 4th distinct outer bucket must evict custom-model-2.
	ctxScoped := WithSignatureCacheScope(context.Background(), "tenant-x")
	if !CacheSignatureBestEffort(ctxScoped, "custom-model-4", "text-4", sig) {
		t.Fatal("CacheSignatureBestEffort(custom-model-4) failed")
	}

	if gotLen := signatureCache.Len(); gotLen != 3 {
		t.Fatalf("signatureCache.Len() = %d, want 3", gotLen)
	}
	if got := GetCachedSignature("custom-model-2", "text-2"); got != "" {
		t.Fatalf("expected LRU outer bucket custom-model-2 to be evicted, got %q", got)
	}
	if got := GetCachedSignature("custom-model-1", "text-1"); got != sig {
		t.Fatalf("expected custom-model-1 to remain cached, got %q", got)
	}
	if got := GetCachedSignature("custom-model-3", "text-3"); got != sig {
		t.Fatalf("expected custom-model-3 to remain cached, got %q", got)
	}
	if got, err := GetCachedSignatureRequired(ctxScoped, "custom-model-4", "text-4"); err != nil || got != sig {
		t.Fatalf("expected custom-model-4 to remain cached, got %q err=%v", got, err)
	}
}

func TestCachesConcurrentHighCardinalityMemoryBounds(t *testing.T) {
	useFakeSignatureKVClient(t, newFakeSignatureKVClient(), false, nil)
	prevMaxGroups := signatureCacheMaxGroups
	prevAntiBytes := antigravityReasoningReplayCacheMaxTotalBytes
	prevCodexBytes := codexReasoningReplayCacheMaxTotalBytes
	prevXAIBytes := xaiReasoningReplayCacheMaxTotalBytes
	prevWebBytes := claudeWebSearchResultMaxTotalBytes

	signatureCacheMaxGroups = 16
	antigravityReasoningReplayCacheMaxTotalBytes = 4096
	codexReasoningReplayCacheMaxTotalBytes = 4096
	xaiReasoningReplayCacheMaxTotalBytes = 4096
	claudeWebSearchResultMaxTotalBytes = 4096

	ClearSignatureCache("")
	ClearAntigravityReasoningReplayCache()
	ClearCodexReasoningReplayCache()
	ClearXAIReasoningReplayCache()
	ClearClaudeWebSearchResultCache()

	t.Cleanup(func() {
		signatureCacheMaxGroups = prevMaxGroups
		antigravityReasoningReplayCacheMaxTotalBytes = prevAntiBytes
		codexReasoningReplayCacheMaxTotalBytes = prevCodexBytes
		xaiReasoningReplayCacheMaxTotalBytes = prevXAIBytes
		claudeWebSearchResultMaxTotalBytes = prevWebBytes
		ClearSignatureCache("")
		ClearAntigravityReasoningReplayCache()
		ClearCodexReasoningReplayCache()
		ClearXAIReasoningReplayCache()
		ClearClaudeWebSearchResultCache()
	})

	const workers = 8
	const perWorker = 40
	sig := "concurrentSig1234567890123456789012345678901234567890123"
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		workerID := w
		go func() {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				key := fmt.Sprintf("w%d-i%d", workerID, i)
				ctx := WithSignatureCacheScope(context.Background(), "scope-"+key)
				CacheSignatureBestEffort(ctx, "unknown-model-"+key, "thought-"+key, sig)
				_, _ = GetCachedSignatureRequired(ctx, "unknown-model-"+key, "thought-"+key)

				CacheAntigravityReasoningReplayItems("gemini-3-pro", key, [][]byte{antigravityReplayTestItem("sig-" + key + "-1234567890123456")})
				_, _ = GetAntigravityReasoningReplayItems("gemini-3-pro", key)

				CacheCodexReasoningReplayItems("gpt-5", key, [][]byte{validCodexReasoningReplayItemForTest(byte(workerID + i))})
				_, _ = GetCodexReasoningReplayItems("gpt-5", key)

				CacheXAIReasoningReplayItems("grok-4", key, [][]byte{[]byte(`{"type":"reasoning","encrypted_content":"` + validGrokEncryptedContentForReplayCacheTest() + `"}`)})
				_, _ = GetXAIReasoningReplayItems("grok-4", key)

				CacheClaudeWebSearchResultBestEffort(context.Background(), key, "tool", bytes.Repeat([]byte("z"), 256), time.Hour, 1024)
				_, _ = GetClaudeWebSearchResult(key, "tool")
			}
		}()
	}
	wg.Wait()

	if got := signatureCache.Len(); got > 16 {
		t.Fatalf("signatureCache.Len() = %d, exceeds cap 16", got)
	}
	antigravityReasoningReplayMu.Lock()
	antiBytes := antigravityReasoningReplayTotalBytes
	antigravityReasoningReplayMu.Unlock()
	if antiBytes > 4096 {
		t.Fatalf("antigravityReasoningReplayTotalBytes = %d, exceeds cap 4096", antiBytes)
	}
	codexReasoningReplayMu.Lock()
	codexBytes := codexReasoningReplayTotalBytes
	codexReasoningReplayMu.Unlock()
	if codexBytes > 4096 {
		t.Fatalf("codexReasoningReplayTotalBytes = %d, exceeds cap 4096", codexBytes)
	}
	xaiReasoningReplayMu.Lock()
	xaiBytes := xaiReasoningReplayTotalBytes
	xaiReasoningReplayMu.Unlock()
	if xaiBytes > 4096 {
		t.Fatalf("xaiReasoningReplayTotalBytes = %d, exceeds cap 4096", xaiBytes)
	}
	claudeWebSearchResultMu.Lock()
	webBytes := claudeWebSearchResultTotalBytes
	claudeWebSearchResultMu.Unlock()
	if webBytes > 4096 {
		t.Fatalf("claudeWebSearchResultTotalBytes = %d, exceeds cap 4096", webBytes)
	}
}

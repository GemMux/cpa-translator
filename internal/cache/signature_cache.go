package cache

import (
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	homekv "github.com/gemmux/cpa-translator/internal/home"
	internalsignature "github.com/gemmux/cpa-translator/internal/signature"
	log "github.com/sirupsen/logrus"
)

// SignatureEntry holds a cached thinking signature with timestamp
type SignatureEntry struct {
	Signature string
	Timestamp time.Time
}

const (
	// SignatureCacheTTL is the default lifetime for cached thought signatures
	// and Antigravity thought-signature ownership leases.
	SignatureCacheTTL = 7 * 24 * time.Hour

	// SignatureTextHashLen is the length of the hash key (16 hex chars = 64-bit key space)
	SignatureTextHashLen = 16

	// MinValidSignatureLen is the minimum length for a signature to be considered valid
	MinValidSignatureLen = 50

	// CacheCleanupInterval controls how often stale entries are purged
	CacheCleanupInterval = 10 * time.Minute

	// SignatureCacheMaxEntries bounds the maximum number of local cached
	// signatures retained per model-group bucket.
	SignatureCacheMaxEntries = 10240

	// SignatureCacheMaxGroups bounds the maximum number of outer (scope, modelGroup)
	// buckets retained in local process memory. Least recently used buckets are evicted.
	SignatureCacheMaxGroups = 1024
)

var (
	signatureCacheMaxEntries = SignatureCacheMaxEntries
	signatureCacheMaxGroups  = SignatureCacheMaxGroups
)

type groupCacheStoreEntry struct {
	key   string
	cache *groupCache
}

// groupCacheStore is a bounded outer LRU map of (scope, modelGroup) -> *groupCache.
// Locking invariant: mu is NEVER held while acquiring any groupCache.mu; callers
// may call CompareAndDelete while holding groupCache.mu, making lock order strictly
// groupCache.mu -> groupCacheStore.mu.
type groupCacheStore struct {
	mu      sync.Mutex
	entries map[string]*list.Element
	order   *list.List
}

func newGroupCacheStore() *groupCacheStore {
	return &groupCacheStore{
		entries: make(map[string]*list.Element),
		order:   list.New(),
	}
}

func (s *groupCacheStore) Load(key string) (any, bool) {
	s.mu.Lock()
	elem, ok := s.entries[key]
	if !ok {
		s.mu.Unlock()
		return nil, false
	}
	s.order.MoveToFront(elem)
	sc := elem.Value.(groupCacheStoreEntry).cache
	s.mu.Unlock()
	return sc, true
}

func (s *groupCacheStore) Peek(key string) (*groupCache, bool) {
	s.mu.Lock()
	elem, ok := s.entries[key]
	if !ok {
		s.mu.Unlock()
		return nil, false
	}
	sc := elem.Value.(groupCacheStoreEntry).cache
	s.mu.Unlock()
	return sc, true
}

func (s *groupCacheStore) GetOrCreate(key string, create func() *groupCache) *groupCache {
	maxGroups := signatureCacheMaxGroups
	if maxGroups < 1 {
		maxGroups = 1
	}
	s.mu.Lock()
	if elem, ok := s.entries[key]; ok {
		s.order.MoveToFront(elem)
		sc := elem.Value.(groupCacheStoreEntry).cache
		s.mu.Unlock()
		return sc
	}
	sc := create()
	elem := s.order.PushFront(groupCacheStoreEntry{key: key, cache: sc})
	s.entries[key] = elem

	var evicted []*groupCache
	for s.order.Len() > maxGroups {
		oldest := s.order.Back()
		if oldest == nil {
			break
		}
		item := oldest.Value.(groupCacheStoreEntry)
		delete(s.entries, item.key)
		s.order.Remove(oldest)
		evicted = append(evicted, item.cache)
	}
	s.mu.Unlock()

	for _, old := range evicted {
		old.mu.Lock()
		old.clearLocked()
		old.deleted = true
		old.mu.Unlock()
	}
	return sc
}

func (s *groupCacheStore) CompareAndDelete(key string, target *groupCache) bool {
	s.mu.Lock()
	elem, ok := s.entries[key]
	if !ok || elem.Value.(groupCacheStoreEntry).cache != target {
		s.mu.Unlock()
		return false
	}
	delete(s.entries, key)
	s.order.Remove(elem)
	s.mu.Unlock()
	return true
}

func (s *groupCacheStore) Range(fn func(key string, sc *groupCache) bool) {
	s.mu.Lock()
	snapshot := make([]groupCacheStoreEntry, 0, len(s.entries))
	for elem := s.order.Front(); elem != nil; elem = elem.Next() {
		snapshot = append(snapshot, elem.Value.(groupCacheStoreEntry))
	}
	s.mu.Unlock()

	for _, item := range snapshot {
		if !fn(item.key, item.cache) {
			return
		}
	}
}

func (s *groupCacheStore) Len() int {
	s.mu.Lock()
	n := len(s.entries)
	s.mu.Unlock()
	return n
}

// signatureCache stores signatures by credential scope and model group -> textHash -> SignatureEntry
var signatureCache = newGroupCacheStore()

type signatureCacheScopeContextKey struct{}

type signatureCacheScopeValue struct {
	scope string
	bound bool
}

// WithSignatureCacheScope isolates signature recovery to one upstream credential.
func WithSignatureCacheScope(ctx context.Context, scope string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, signatureCacheScopeContextKey{}, signatureCacheScopeValue{
		scope: strings.TrimSpace(scope),
		bound: true,
	})
}

// SignatureCacheScope returns the bound upstream credential signature scope on ctx.
func SignatureCacheScope(ctx context.Context) (string, bool) {
	return signatureCacheScope(ctx)
}

func signatureCacheScope(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}
	value, ok := ctx.Value(signatureCacheScopeContextKey{}).(signatureCacheScopeValue)
	return value.scope, ok && value.bound
}

// RequireSignatureCacheScope prevents unscoped legacy fallback on security-sensitive paths.
func RequireSignatureCacheScope(ctx context.Context) context.Context {
	if _, bound := signatureCacheScope(ctx); bound {
		return ctx
	}
	return WithSignatureCacheScope(ctx, "")
}

func signatureCacheGroupKey(modelName, scope string) string {
	groupKey := GetModelGroup(modelName)
	if scope == "" {
		return groupKey
	}
	return homekv.HashKeyPart(scope) + "\x00" + groupKey
}

// cacheCleanupOnce ensures the background cleanup goroutine starts only once
var cacheCleanupOnce sync.Once

type signatureKVClient interface {
	KVGet(ctx context.Context, key string) ([]byte, bool, error)
	KVSet(ctx context.Context, key string, value []byte, opts homekv.KVSetOptions) (bool, error)
	KVDel(ctx context.Context, keys ...string) (int64, error)
	KVExpire(ctx context.Context, key string, ttl time.Duration) (bool, error)
}

var currentSignatureKVClient = func() (signatureKVClient, bool, error) {
	return homekv.CurrentKVClient()
}

type groupCacheEntry struct {
	key   string
	entry SignatureEntry
}

// groupCache is the inner bounded LRU cache for a model group bucket.
type groupCache struct {
	mu         sync.RWMutex
	maxEntries int
	entries    map[string]*list.Element
	order      *list.List
	deleted    bool
}

func newGroupCache(maxEntries int) *groupCache {
	if maxEntries < 1 {
		maxEntries = 1
	}
	return &groupCache{
		maxEntries: maxEntries,
		entries:    make(map[string]*list.Element),
		order:      list.New(),
	}
}

func (sc *groupCache) setLocked(key string, entry SignatureEntry) {
	if elem, ok := sc.entries[key]; ok {
		elem.Value = groupCacheEntry{key: key, entry: entry}
		sc.order.MoveToFront(elem)
		return
	}
	elem := sc.order.PushFront(groupCacheEntry{key: key, entry: entry})
	sc.entries[key] = elem
	for sc.order.Len() > sc.maxEntries {
		oldest := sc.order.Back()
		if oldest == nil {
			break
		}
		evicted := oldest.Value.(groupCacheEntry)
		delete(sc.entries, evicted.key)
		sc.order.Remove(oldest)
	}
}

func (sc *groupCache) getLocked(key string, now time.Time, ttl time.Duration) (SignatureEntry, bool) {
	elem, ok := sc.entries[key]
	if !ok {
		return SignatureEntry{}, false
	}
	item := elem.Value.(groupCacheEntry)
	if now.Sub(item.entry.Timestamp) > ttl {
		delete(sc.entries, key)
		sc.order.Remove(elem)
		return SignatureEntry{}, false
	}
	// Refresh TTL on access (sliding expiration) and promote LRU recency.
	item.entry.Timestamp = now
	elem.Value = item
	sc.order.MoveToFront(elem)
	return item.entry, true
}

func (sc *groupCache) deleteLocked(key string) {
	if elem, ok := sc.entries[key]; ok {
		delete(sc.entries, key)
		sc.order.Remove(elem)
	}
}

func (sc *groupCache) purgeExpiredLocked(now time.Time, ttl time.Duration) {
	for elem := sc.order.Front(); elem != nil; {
		next := elem.Next()
		item := elem.Value.(groupCacheEntry)
		if now.Sub(item.entry.Timestamp) > ttl {
			delete(sc.entries, item.key)
			sc.order.Remove(elem)
		}
		elem = next
	}
}

func (sc *groupCache) clearLocked() {
	clear(sc.entries)
	sc.order.Init()
}

func (sc *groupCache) lenLocked() int {
	return len(sc.entries)
}

// hashText creates a stable, Unicode-safe key from text content
func hashText(text string) string {
	h := sha256.Sum256([]byte(text))
	return hex.EncodeToString(h[:])[:SignatureTextHashLen]
}

// getOrCreateGroupCache gets or creates a cache bucket for a model group
func getOrCreateGroupCache(groupKey string) *groupCache {
	// Start background cleanup on first access
	cacheCleanupOnce.Do(startCacheCleanup)

	return signatureCache.GetOrCreate(groupKey, func() *groupCache {
		return newGroupCache(signatureCacheMaxEntries)
	})
}

// startCacheCleanup launches a background goroutine that periodically
// removes caches where all entries have expired.
func startCacheCleanup() {
	go func() {
		ticker := time.NewTicker(CacheCleanupInterval)
		defer ticker.Stop()
		for range ticker.C {
			purgeExpiredCaches()
		}
	}()
}

// purgeExpiredCaches removes caches with no valid (non-expired) entries.
func purgeExpiredCaches() {
	now := time.Now()
	signatureCache.Range(func(key string, sc *groupCache) bool {
		sc.mu.Lock()
		// Remove expired entries
		sc.purgeExpiredLocked(now, ThoughtSignatureTTL())
		// Remove cache bucket while holding the lock to prevent TOCTOU eviction.
		if sc.lenLocked() == 0 && !sc.deleted {
			sc.deleted = true
			signatureCache.CompareAndDelete(key, sc)
		}
		sc.mu.Unlock()
		return true
	})
	purgeExpiredCodexReasoningReplayCache(now)
	purgeExpiredXAIReasoningReplayCache(now)
	purgeExpiredAntigravityReasoningReplayCache(now)
	purgeExpiredKimiThinkingReplayCache(now)
	purgeExpiredClaudeThinkingReplayCache(now)
	purgeExpiredClaudeWebSearchResultCache(now)
}

// CacheSignature stores a thinking signature for a given model group and text.
// Used for Claude models that require signed thinking blocks in multi-turn conversations.
func CacheSignature(modelName, text, signature string) {
	CacheSignatureBestEffort(context.Background(), modelName, text, signature)
}

// CacheSignatureBestEffort stores a thinking signature for completed response paths.
func CacheSignatureBestEffort(ctx context.Context, modelName, text, signature string) bool {
	if text == "" || signature == "" {
		return false
	}
	if len(signature) < MinValidSignatureLen {
		return false
	}
	scope, scopeBound := signatureCacheScope(ctx)
	if scopeBound && scope == "" {
		return false
	}

	if client, homeMode, errClient := currentSignatureKVClient(); homeMode {
		if errClient != nil {
			log.Errorf("home kv best-effort signature set failed prefix=cpa:signature:*: %v", errClient)
			return false
		}
		written, errSet := client.KVSet(ctx, signatureKVKeyScoped(modelName, scope, text), []byte(signature), homekv.KVSetOptions{EX: ThoughtSignatureTTL()})
		if errSet != nil {
			log.Errorf("home kv best-effort signature set failed prefix=cpa:signature:*: %v", errSet)
			return false
		}
		return written
	}

	groupKey := signatureCacheGroupKey(modelName, scope)
	textHash := hashText(text)
	for {
		sc := getOrCreateGroupCache(groupKey)
		sc.mu.Lock()
		if sc.deleted {
			sc.mu.Unlock()
			continue
		}
		sc.setLocked(textHash, SignatureEntry{
			Signature: signature,
			Timestamp: time.Now(),
		})
		sc.mu.Unlock()
		return true
	}
}

// GetCachedSignature retrieves a legacy, unscoped signature for compatibility callers.
func GetCachedSignature(modelName, text string) string {
	signature, errSignature := getCachedSignatureRequired(context.Background(), modelName, text, true)
	if errSignature != nil {
		return ""
	}
	return signature
}

// GetCachedSignatureRequired retrieves a scoped signature for request-time paths.
func GetCachedSignatureRequired(ctx context.Context, modelName, text string) (string, error) {
	return getCachedSignatureRequired(ctx, modelName, text, false)
}

func getCachedSignatureRequired(ctx context.Context, modelName, text string, allowLegacyScope bool) (string, error) {
	scope, scopeBound := signatureCacheScope(ctx)
	modelGroup := GetModelGroup(modelName)
	if scopeBound && scope == "" && !allowLegacyScope {
		if modelGroup == "gemini" {
			return "skip_thought_signature_validator", nil
		}
		return "", nil
	}
	groupKey := signatureCacheGroupKey(modelName, scope)

	if text == "" {
		if modelGroup == "gemini" {
			return "skip_thought_signature_validator", nil
		}
		return "", nil
	}

	if client, homeMode, errClient := currentSignatureKVClient(); homeMode {
		if errClient != nil {
			return "", errClient
		}
		key := signatureKVKeyScoped(modelName, scope, text)
		raw, found, errGet := client.KVGet(ctx, key)
		if errGet != nil {
			return "", errGet
		}
		if !found {
			if modelGroup == "gemini" {
				return "skip_thought_signature_validator", nil
			}
			return "", nil
		}
		if _, errExpire := client.KVExpire(ctx, key, ThoughtSignatureTTL()); errExpire != nil {
			return "", errExpire
		}
		return string(raw), nil
	}

	val, ok := signatureCache.Load(groupKey)
	if !ok {
		if modelGroup == "gemini" {
			return "skip_thought_signature_validator", nil
		}
		return "", nil
	}
	sc := val.(*groupCache)

	textHash := hashText(text)

	now := time.Now()

	sc.mu.Lock()
	entry, exists := sc.getLocked(textHash, now, ThoughtSignatureTTL())
	sc.mu.Unlock()
	if !exists {
		if modelGroup == "gemini" {
			return "skip_thought_signature_validator", nil
		}
		return "", nil
	}

	return entry.Signature, nil
}

// ClearSignatureCache clears signature cache for a specific model group or all groups.
func ClearSignatureCache(modelName string) {
	if modelName == "" {
		signatureCache.Range(func(key string, sc *groupCache) bool {
			clearGroupCache(key, sc)
			return true
		})
		return
	}
	groupKey := GetModelGroup(modelName)
	signatureCache.Range(func(cacheKey string, sc *groupCache) bool {
		if cacheKey == groupKey || strings.HasSuffix(cacheKey, "\x00"+groupKey) {
			clearGroupCache(cacheKey, sc)
		}
		return true
	})
}

func clearGroupCache(key string, sc *groupCache) {
	sc.mu.Lock()
	sc.clearLocked()
	if !sc.deleted {
		sc.deleted = true
		signatureCache.CompareAndDelete(key, sc)
	}
	sc.mu.Unlock()
}

// DeleteCachedSignatureRequired removes one exact cached signature.
func DeleteCachedSignatureRequired(ctx context.Context, modelName, text string) error {
	if text == "" {
		return nil
	}
	scope, scopeBound := signatureCacheScope(ctx)
	if scopeBound && scope == "" {
		return nil
	}
	if client, homeMode, errClient := currentSignatureKVClient(); homeMode {
		if errClient != nil {
			return errClient
		}
		_, errDel := client.KVDel(ctx, signatureKVKeyScoped(modelName, scope, text))
		return errDel
	}
	groupKey := signatureCacheGroupKey(modelName, scope)
	textHash := hashText(text)
	sc, ok := signatureCache.Peek(groupKey)
	if !ok {
		return nil
	}
	sc.mu.Lock()
	sc.deleteLocked(textHash)
	if sc.lenLocked() == 0 && !sc.deleted {
		sc.deleted = true
		signatureCache.CompareAndDelete(groupKey, sc)
	}
	sc.mu.Unlock()
	return nil
}

// HasValidSignature checks if a signature is valid (non-empty and long enough)
func HasValidSignature(modelName, signature string) bool {
	return (signature != "" && len(signature) >= MinValidSignatureLen) || (signature == "skip_thought_signature_validator" && GetModelGroup(modelName) == "gemini")
}

// GetModelGroup resolves the signature cache family for modelName via
// signature.SignatureProviderFromModelName so cache bucketing stays strictly
// aligned with provider compatibility classification.
func GetModelGroup(modelName string) string {
	switch internalsignature.SignatureProviderFromModelName(modelName) {
	case internalsignature.SignatureProviderClaude:
		return "claude"
	case internalsignature.SignatureProviderGemini:
		return "gemini"
	case internalsignature.SignatureProviderGPT:
		return "gpt"
	default:
		return modelName
	}
}

func signatureKVKey(modelName, text string) string {
	return signatureKVKeyScoped(modelName, "", text)
}

func signatureKVKeyScoped(modelName, scope, text string) string {
	parts := []string{"cpa:signature"}
	if scope = strings.TrimSpace(scope); scope != "" {
		parts = append(parts, homekv.HashKeyPart(scope))
	}
	parts = append(parts, GetModelGroup(modelName), homekv.HashKeyPart(text))
	return strings.Join(parts, ":")
}

var signatureCacheEnabled atomic.Bool
var signatureBypassStrictMode atomic.Bool
var thoughtSignatureTTL atomic.Int64

func init() {
	signatureCacheEnabled.Store(true)
	signatureBypassStrictMode.Store(false)
	thoughtSignatureTTL.Store(int64(SignatureCacheTTL))
}

// SetThoughtSignatureTTL configures the global TTL for cached thought signatures
// and Antigravity thought-signature ownership leases. Non-positive values reset
// the TTL to SignatureCacheTTL, and sub-second durations are rounded up to whole
// seconds so in-memory, bbolt EX, and Home KV backends enforce identical lifetimes.
func SetThoughtSignatureTTL(ttl time.Duration) {
	if ttl <= 0 {
		ttl = SignatureCacheTTL
	} else if rem := ttl % time.Second; rem != 0 {
		ttl += time.Second - rem
	}
	previous := time.Duration(thoughtSignatureTTL.Swap(int64(ttl)))
	if previous == ttl {
		return
	}
	log.Debugf("thought signature cache TTL updated: %s -> %s", previous, ttl)
}

// ThoughtSignatureTTL returns the active global TTL for cached thought signatures
// and Antigravity thought-signature ownership leases.
func ThoughtSignatureTTL() time.Duration {
	if ttl := time.Duration(thoughtSignatureTTL.Load()); ttl > 0 {
		return ttl
	}
	return SignatureCacheTTL
}

// SetSignatureCacheEnabled switches Antigravity signature handling between cache mode and bypass mode.
func SetSignatureCacheEnabled(enabled bool) {
	previous := signatureCacheEnabled.Swap(enabled)
	if previous == enabled {
		return
	}
	if !enabled {
		log.Info("antigravity signature cache DISABLED - bypass mode active, cached signatures will not be used for request translation")
	}
}

// SignatureCacheEnabled returns whether signature cache validation is enabled.
func SignatureCacheEnabled() bool {
	return signatureCacheEnabled.Load()
}

// SetSignatureBypassStrictMode controls whether bypass mode uses strict protobuf-tree validation.
func SetSignatureBypassStrictMode(strict bool) {
	previous := signatureBypassStrictMode.Swap(strict)
	if previous == strict {
		return
	}
	if strict {
		log.Debug("antigravity bypass signature validation: strict mode (protobuf tree)")
	} else {
		log.Debug("antigravity bypass signature validation: basic mode (R/E + 0x12)")
	}
}

// SignatureBypassStrictMode returns whether bypass mode uses strict protobuf-tree validation.
func SignatureBypassStrictMode() bool {
	return signatureBypassStrictMode.Load()
}

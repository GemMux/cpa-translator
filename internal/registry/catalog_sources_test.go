package registry

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MoeForge/moego/json"
)

func TestCatalogFetcherSources(t *testing.T) {
	for _, tc := range []struct {
		name     string
		data     []byte
		validate func([]byte) error
	}{
		{"general", embeddedModelsJSON, validateCatalogBytes},
		{"codex", embeddedCodexClientModelsJSON, ValidateCodexClientModelsJSON},
		{"devin", embeddedDevinModelsJSON, validateDevinCatalogBytes},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			defaultPath := filepath.Join(dir, "default.json")
			if errWrite := os.WriteFile(defaultPath, tc.data, 0600); errWrite != nil {
				t.Fatal(errWrite)
			}
			path := filepath.Join(dir, "catalog.json")
			if errWrite := os.WriteFile(path, tc.data, 0600); errWrite != nil {
				t.Fatal(errWrite)
			}
			brokenPath := filepath.Join(dir, "broken.json")
			if errWrite := os.WriteFile(brokenPath, []byte("invalid"), 0600); errWrite != nil {
				t.Fatal(errWrite)
			}
			fetch := catalogFetcher(tc.data, []string{defaultPath}, tc.validate)
			for _, source := range []string{embeddedCatalogSource, path} {
				data, errFetch := fetch(context.Background(), source)
				if errFetch != nil || string(data) != string(tc.data) {
					t.Fatalf("source %s: %v", source, errFetch)
				}
			}
			for _, source := range []string{brokenPath, path + ".missing", "https://example.com/catalog.json", "http://127.0.0.1/catalog.json"} {
				if _, errFetch := fetch(context.Background(), source); errFetch == nil {
					t.Fatalf("accepted invalid or remote source %q", source)
				}
			}
			if data, errFetch := fetch(context.Background(), ""); errFetch != nil || string(data) != string(tc.data) {
				t.Fatalf("default local source: %v", errFetch)
			}
			embeddedOnlyFetch := catalogFetcher(tc.data, nil, tc.validate)
			if data, errFetch := embeddedOnlyFetch(context.Background(), ""); errFetch != nil || string(data) != string(tc.data) {
				t.Fatalf("default embedded fallback: %v", errFetch)
			}
			if errWrite := os.WriteFile(path, []byte("invalid"), 0600); errWrite != nil {
				t.Fatal(errWrite)
			}
			if _, errFetch := fetch(context.Background(), path); errFetch == nil {
				t.Fatal("file was not reread")
			}
		})
	}
}

func TestCatalogSourceSwitchRejectsStalePublication(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	published := make(chan string, 3)
	u := &catalogUpdater{
		generation: 1,
		fetch: func(ctx context.Context, source string) ([]byte, error) {
			if source == "old" {
				close(started)
				<-release
			}
			return []byte(source), nil
		},
		publish: func(data []byte) ([]string, error) { published <- string(data); return nil, nil },
	}
	go func() { u.refresh(ctx, "old", 1); close(done) }()
	<-started
	u.configure(ctx, "new")
	select {
	case value := <-published:
		if value != "new" {
			t.Fatalf("published %s", value)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("new source blocked behind old fetch")
	}
	close(release)
	<-done
	select {
	case value := <-published:
		t.Fatalf("stale publication: %s", value)
	default:
	}
	u.configure(ctx, "new")
	u.mu.Lock()
	generation := u.generation
	u.mu.Unlock()
	if generation != 2 {
		t.Fatal("unchanged source restarted")
	}
}

func TestCatalogRefreshKeepsLastValidData(t *testing.T) {
	last := "last valid"
	u := &catalogUpdater{
		fetch:   func(context.Context, string) ([]byte, error) { return nil, errors.New("unavailable") },
		publish: func(data []byte) ([]string, error) { last = string(data); return nil, nil },
	}
	u.refresh(context.Background(), "", 0)
	if last != "last valid" {
		t.Fatal("failed fetch changed catalog")
	}
	u.fetch = func(context.Context, string) ([]byte, error) { return []byte("invalid"), nil }
	u.publish = func([]byte) ([]string, error) { return nil, errors.New("invalid") }
	u.refresh(context.Background(), "", 0)
	if last != "last valid" {
		t.Fatal("invalid catalog changed data")
	}
}

func TestRefreshModelCatalogsOnDemand(t *testing.T) {
	oldModels := getModels()
	oldCodex, _ := GetCodexClientModelsSnapshot()
	oldDevin, _ := GetDevinModelsSnapshot()
	oldModelsURLs := modelsURLs
	oldGeneralPublish := generalCatalogUpdater.publish
	oldCodexPublish := codexCatalogUpdater.publish
	oldCodexFetch := codexCatalogUpdater.fetchWithSource
	oldDevinPublish := devinCatalogUpdater.publish
	catalogRuntime.Lock()
	oldCtx, oldLocal, oldSources, oldHome := catalogRuntime.ctx, catalogRuntime.local, catalogRuntime.sources, catalogRuntime.home
	catalogRuntime.Unlock()
	refreshCallbackMu.Lock()
	previousCallback, previousPending := refreshCallback, pendingRefreshChanges
	pendingRefreshChanges = nil
	var cbMu sync.Mutex
	var notified [][]string
	refreshCallback = func(providers []string) {
		cbMu.Lock()
		notified = append(notified, append([]string(nil), providers...))
		cbMu.Unlock()
	}
	refreshCallbackMu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	defer func() {
		cancel()
		modelsCatalogStore.mu.Lock()
		modelsCatalogStore.data = oldModels
		modelsCatalogStore.mu.Unlock()
		_, _ = loadCodexClientModelsFromBytes(oldCodex, "restore")
		_, _ = loadDevinModelsFromBytes(oldDevin, "restore")
		SetLocalModelCatalogs(oldLocal)
		generalCatalogUpdater.mu.Lock()
		if generalCatalogUpdater.cancel != nil {
			generalCatalogUpdater.cancel()
		}
		generalCatalogUpdater.cancel = nil
		generalCatalogUpdater.ctx = nil
		generalCatalogUpdater.source = ""
		generalCatalogUpdater.publish = oldGeneralPublish
		generalCatalogUpdater.mu.Unlock()
		codexCatalogUpdater.mu.Lock()
		if codexCatalogUpdater.cancel != nil {
			codexCatalogUpdater.cancel()
		}
		codexCatalogUpdater.cancel = nil
		codexCatalogUpdater.ctx = nil
		codexCatalogUpdater.source = ""
		codexCatalogUpdater.publish = oldCodexPublish
		codexCatalogUpdater.fetchWithSource = oldCodexFetch
		codexCatalogUpdater.mu.Unlock()
		devinCatalogUpdater.mu.Lock()
		if devinCatalogUpdater.cancel != nil {
			devinCatalogUpdater.cancel()
		}
		devinCatalogUpdater.cancel = nil
		devinCatalogUpdater.ctx = nil
		devinCatalogUpdater.source = ""
		devinCatalogUpdater.publish = oldDevinPublish
		devinCatalogUpdater.mu.Unlock()
		modelsURLs = oldModelsURLs
		catalogRuntime.Lock()
		catalogRuntime.ctx = oldCtx
		catalogRuntime.sources = oldSources
		catalogRuntime.home = oldHome
		catalogRuntime.Unlock()
		refreshCallbackMu.Lock()
		refreshCallback, pendingRefreshChanges = previousCallback, previousPending
		refreshCallbackMu.Unlock()
	}()

	generalPublished := make(chan struct{}, 8)
	codexPublished := make(chan struct{}, 8)
	devinPublished := make(chan struct{}, 8)
	generalCatalogUpdater.mu.Lock()
	generalCatalogUpdater.publish = func(data []byte) ([]string, error) {
		changed, errPub := oldGeneralPublish(data)
		if errPub == nil {
			select {
			case generalPublished <- struct{}{}:
			default:
			}
		}
		return changed, errPub
	}
	generalCatalogUpdater.mu.Unlock()
	codexCatalogUpdater.mu.Lock()
	codexCatalogUpdater.publish = func(data []byte) ([]string, error) {
		changed, errPub := oldCodexPublish(data)
		if errPub == nil {
			select {
			case codexPublished <- struct{}{}:
			default:
			}
		}
		return changed, errPub
	}
	codexCatalogUpdater.mu.Unlock()
	devinCatalogUpdater.mu.Lock()
	devinCatalogUpdater.publish = func(data []byte) ([]string, error) {
		changed, errPub := oldDevinPublish(data)
		if errPub == nil {
			select {
			case devinPublished <- struct{}{}:
			default:
			}
		}
		return changed, errPub
	}
	devinCatalogUpdater.mu.Unlock()

	dir := t.TempDir()
	generalPath := filepath.Join(dir, "models.json")
	codexPath := filepath.Join(dir, "codex.json")
	devinPath := filepath.Join(dir, "devin.json")
	if errWrite := os.WriteFile(generalPath, embeddedModelsJSON, 0600); errWrite != nil {
		t.Fatal(errWrite)
	}
	if errWrite := os.WriteFile(codexPath, embeddedCodexClientModelsJSON, 0600); errWrite != nil {
		t.Fatal(errWrite)
	}
	if errWrite := os.WriteFile(devinPath, embeddedDevinModelsJSON, 0600); errWrite != nil {
		t.Fatal(errWrite)
	}

	SetLocalModelCatalogs(false)
	sources := CatalogSources{
		Catalog:      generalPath,
		CodexCatalog: codexPath,
		DevinCatalog: devinPath,
	}
	StartModelCatalogUpdaters(ctx, sources, false)
	for _, ch := range []<-chan struct{}{generalPublished, codexPublished, devinPublished} {
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for initial catalog publication")
		}
	}

	var rawGeneral map[string]json.RawMessage
	if err := json.Unmarshal(embeddedModelsJSON, &rawGeneral); err != nil {
		t.Fatal(err)
	}
	var claudeSection []map[string]any
	if err := json.Unmarshal(rawGeneral["claude"], &claudeSection); err != nil {
		t.Fatal(err)
	}
	claudeSection = append(claudeSection, map[string]any{
		"id":           "claude-on-demand-7039",
		"display_name": "Claude On-Demand 7039",
	})
	updatedClaudeBytes, err := json.Marshal(claudeSection)
	if err != nil {
		t.Fatal(err)
	}
	rawGeneral["claude"] = updatedClaudeBytes
	mutatedGeneralBytes, err := json.Marshal(rawGeneral)
	if err != nil {
		t.Fatal(err)
	}
	if errWrite := os.WriteFile(generalPath, mutatedGeneralBytes, 0600); errWrite != nil {
		t.Fatal(errWrite)
	}
	if errWrite := os.WriteFile(devinPath, []byte(`{"devin":[{"id":"devin/on-demand-7039","display_name":"Devin On-Demand 7039"}]}`), 0600); errWrite != nil {
		t.Fatal(errWrite)
	}

	cbMu.Lock()
	notified = nil
	cbMu.Unlock()

	res, errRefresh := RefreshModelCatalogs(ctx)
	if errRefresh != nil {
		t.Fatalf("RefreshModelCatalogs failed: %v", errRefresh)
	}
	if res.Catalog != generalPath || res.CodexCatalog != codexPath || res.DevinCatalog != devinPath {
		t.Fatalf("unexpected sources in result: %+v", res)
	}
	if !slices.Contains(res.ChangedProviders, "claude") || !slices.Contains(res.ChangedProviders, "devin") {
		t.Fatalf("changed_providers = %v, want claude and devin", res.ChangedProviders)
	}
	foundClaude := false
	for _, m := range GetStaticModelDefinitionsByChannel("claude") {
		if m != nil && m.ID == "claude-on-demand-7039" {
			foundClaude = true
			break
		}
	}
	if !foundClaude {
		t.Fatal("expected claude-on-demand-7039 to be present after on-demand refresh")
	}
	if LookupDevinModel("devin/on-demand-7039") == nil {
		t.Fatal("expected devin/on-demand-7039 to be present after on-demand refresh")
	}
	cbMu.Lock()
	gotNotified := append([][]string(nil), notified...)
	cbMu.Unlock()
	if len(gotNotified) == 0 {
		t.Fatal("expected ModelRefreshCallback to be invoked")
	}

	// Verify --local-model (embeddedCatalogSource) and Home (disabled) policy boundaries skip refresh reads.
	SetLocalModelCatalogs(true)
	UpdateModelCatalogSources(CatalogSources{}, true)
	policyRes, errPolicy := RefreshModelCatalogs(ctx)
	if errPolicy != nil {
		t.Fatalf("RefreshModelCatalogs under local+Home policy failed: %v", errPolicy)
	}
	if policyRes.Catalog != "disabled" || policyRes.CodexCatalog != embeddedCatalogSource || policyRes.DevinCatalog != "disabled" {
		t.Fatalf("unexpected policy sources: %+v", policyRes)
	}
	if !policyRes.Catalogs["catalog"].Skipped || !policyRes.Catalogs["codex-catalog"].Skipped || !policyRes.Catalogs["devin-catalog"].Skipped {
		t.Fatalf("expected disabled/embedded catalogs to be skipped: %+v", policyRes.Catalogs)
	}

	// Verify generation fencing on refreshOnDemand when source switches concurrently.
	started, release := make(chan struct{}), make(chan struct{})
	published := make(chan string, 2)
	u := &catalogUpdater{
		source:     "old",
		generation: 1,
		fetch: func(ctx context.Context, source string) ([]byte, error) {
			if source == "old" {
				close(started)
				<-release
			}
			return []byte(source), nil
		},
		publish: func(data []byte) ([]string, error) {
			published <- string(data)
			return nil, nil
		},
	}
	errCh := make(chan error, 1)
	go func() {
		_, errOnDemand := u.refreshOnDemand(context.Background(), "old", nil)
		errCh <- errOnDemand
	}()
	<-started
	u.configure(ctx, "new")
	select {
	case got := <-published:
		if got != "new" {
			t.Fatalf("published %q, want new", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for new source publication")
	}
	close(release)
	if errOnDemand := <-errCh; errOnDemand == nil {
		t.Fatal("expected stale on-demand refresh to fail when generation changed")
	}
	select {
	case stale := <-published:
		t.Fatalf("stale on-demand refresh published %q", stale)
	default:
	}

	// Verify same-source out-of-order completion does not overwrite a newer on-demand refresh.
	var fetchOrder atomic.Int32
	slowStarted, releaseSlow, slowDone := make(chan struct{}), make(chan struct{}), make(chan struct{})
	currentPublished := ""
	sameSourceUpdater := &catalogUpdater{
		source:     "same-source",
		generation: 1,
		fetch: func(ctx context.Context, source string) ([]byte, error) {
			if fetchOrder.Add(1) == 1 {
				close(slowStarted)
				<-releaseSlow
				return []byte("stale-v1"), nil
			}
			return []byte("fresh-v2"), nil
		},
		publish: func(data []byte) ([]string, error) {
			currentPublished = string(data)
			return nil, nil
		},
	}
	go func() {
		sameSourceUpdater.refresh(context.Background(), "same-source", 1)
		close(slowDone)
	}()
	<-slowStarted
	if _, errFresh := sameSourceUpdater.refreshOnDemand(context.Background(), "same-source", nil); errFresh != nil {
		t.Fatalf("fresh on-demand refresh failed: %v", errFresh)
	}
	if currentPublished != "fresh-v2" {
		t.Fatalf("published = %q, want fresh-v2", currentPublished)
	}
	close(releaseSlow)
	<-slowDone
	if currentPublished != "fresh-v2" {
		t.Fatalf("slow periodic refresh overwrote fresh on-demand catalog: got %q", currentPublished)
	}

	// Verify credential notification fires immediately when one catalog publishes even if another is still fetching.
	for _, ch := range []chan struct{}{generalPublished, codexPublished, devinPublished} {
		for len(ch) > 0 {
			<-ch
		}
	}
	blockCodex, releaseCodex := make(chan struct{}), make(chan struct{})
	var releaseCodexOnce sync.Once
	releaseCodexFn := func() {
		releaseCodexOnce.Do(func() {
			close(releaseCodex)
		})
	}
	var blockCodexActive atomic.Bool
	codexCatalogUpdater.mu.Lock()
	codexCatalogUpdater.fetchWithSource = func(fetchCtx context.Context, source string) ([]byte, string, error) {
		if blockCodexActive.CompareAndSwap(true, false) {
			close(blockCodex)
			<-releaseCodex
		}
		return oldCodexFetch(fetchCtx, source)
	}
	codexCatalogUpdater.mu.Unlock()
	defer releaseCodexFn()

	SetLocalModelCatalogs(false)
	UpdateModelCatalogSources(CatalogSources{
		Catalog:      generalPath,
		CodexCatalog: codexPath,
		DevinCatalog: devinPath,
	}, false)
	for _, ch := range []<-chan struct{}{generalPublished, codexPublished, devinPublished} {
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for updated catalog publication")
		}
	}

	devinNotified := make(chan struct{}, 1)
	refreshCallbackMu.Lock()
	refreshCallback = func(providers []string) {
		if slices.Contains(providers, "devin") {
			select {
			case devinNotified <- struct{}{}:
			default:
			}
		}
	}
	refreshCallbackMu.Unlock()

	if errWrite := os.WriteFile(devinPath, []byte(`{"devin":[{"id":"devin/immediate-notify-7039","display_name":"Devin Immediate Notify 7039"}]}`), 0600); errWrite != nil {
		t.Fatal(errWrite)
	}
	blockCodexActive.Store(true)
	refreshDone := make(chan error, 1)
	go func() {
		_, errAll := RefreshModelCatalogs(ctx)
		refreshDone <- errAll
	}()
	<-blockCodex
	select {
	case <-devinNotified:
	case <-time.After(5 * time.Second):
		t.Fatal("credential notification was blocked by another catalog's in-flight fetch")
	}
	releaseCodexFn()
	if errAll := <-refreshDone; errAll != nil {
		t.Fatalf("RefreshModelCatalogs failed: %v", errAll)
	}

	// Verify default source fallback reports the actual local candidate path that succeeded.
	brokenPrimary := filepath.Join(dir, "broken.json")
	if errWrite := os.WriteFile(brokenPrimary, []byte("invalid"), 0600); errWrite != nil {
		t.Fatal(errWrite)
	}
	for _, ch := range []chan struct{}{generalPublished, codexPublished, devinPublished} {
		for len(ch) > 0 {
			<-ch
		}
	}
	modelsURLs = []string{brokenPrimary, generalPath}
	UpdateModelCatalogSources(CatalogSources{
		Catalog:      "",
		CodexCatalog: codexPath,
		DevinCatalog: devinPath,
	}, false)
	select {
	case <-generalPublished:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for fallback catalog publication")
	}
	fallbackRes, errFallback := RefreshModelCatalogs(ctx)
	if errFallback != nil {
		t.Fatalf("RefreshModelCatalogs with fallback failed: %v", errFallback)
	}
	if fallbackRes.Catalog != generalPath || fallbackRes.Sources.Catalog != generalPath || fallbackRes.Catalogs["catalog"].Source != generalPath {
		t.Fatalf("expected fallback source %q, got %+v", generalPath, fallbackRes)
	}
}

func TestReadCatalogSourceLocalFilesOnly(t *testing.T) {
	t.Run("valid_local_file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "devin.json")
		if errWrite := os.WriteFile(path, embeddedDevinModelsJSON, 0600); errWrite != nil {
			t.Fatal(errWrite)
		}
		data, errRead := readCatalogSource(context.Background(), path)
		if errRead != nil {
			t.Fatalf("readCatalogSource(local) error = %v", errRead)
		}
		if string(data) != string(embeddedDevinModelsJSON) {
			t.Fatal("readCatalogSource(local) returned unexpected payload")
		}
	})

	t.Run("rejects_remote_and_relative_sources", func(t *testing.T) {
		for _, source := range []string{
			"https://example.com/models.json",
			"http://127.0.0.1:8080/models.json",
			"relative/models.json",
			"",
		} {
			_, errRead := readCatalogSource(context.Background(), source)
			if errRead == nil {
				t.Fatalf("readCatalogSource(%q) error = nil, want error", source)
			}
			if !strings.Contains(errRead.Error(), "remote catalog fetching is disabled") {
				t.Fatalf("readCatalogSource(%q) unexpected error: %v", source, errRead)
			}
		}
	})

	t.Run("respects_canceled_context", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "devin.json")
		if errWrite := os.WriteFile(path, embeddedDevinModelsJSON, 0600); errWrite != nil {
			t.Fatal(errWrite)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, errRead := readCatalogSource(ctx, path); !errors.Is(errRead, context.Canceled) {
			t.Fatalf("readCatalogSource(canceled) error = %v, want context.Canceled", errRead)
		}
	})
}

func TestCopilotCatalogOmissionAndEmptySection(t *testing.T) {
	original := getModels()
	t.Cleanup(func() {
		modelsCatalogStore.mu.Lock()
		modelsCatalogStore.data = original
		modelsCatalogStore.mu.Unlock()
	})
	for _, tc := range []struct {
		name, raw string
	}{
		{"omitted", `{}`},
		{"empty", `{"copilot":[]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := publishCatalogBytes([]byte(`{"copilot":[{"id":"custom"}]}`)); err != nil {
				t.Fatal(err)
			}
			changed, err := publishCatalogBytes([]byte(tc.raw))
			if err != nil || !slices.Contains(changed, "copilot") {
				t.Fatalf("publish: changed=%v err=%v", changed, err)
			}
			if got := len(GetStaticModelDefinitionsByChannel("copilot")); got != 0 {
				t.Fatalf("got %d presets, want none", got)
			}
		})
	}
}

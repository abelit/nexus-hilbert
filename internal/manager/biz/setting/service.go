// Package setting is the manager-side application service for the
// system_settings key/value store. It sits between the HTTP handler /
// internal callers (like the LLM resolver) and the data repo, adding:
//
//   - In-process cache so hot-path callers (every Chat() in pkg/llm)
//     don't round-trip to the DB on every request.
//   - Sensitive-field masking for list endpoints. The actual cleartext
//     value never leaves the service unless the caller explicitly asks
//     for it via Get (used by the LLM resolver).
//
// Scope: flat / single-tenant. When multi-tenancy lands the
// cache key will need to grow an org_id prefix; today (cat, key) is
// enough.
package setting

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"sync"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/setting"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/infrasyncspec"
	"github.com/abelit/nexus-hilbert/internal/pkg/loginpolicy"
)

// Repo is the persistence surface the service depends on. The concrete
// implementation lives in data/setting/store.
type Repo interface {
	Get(ctx context.Context, category, key string) (*model.Setting, error)
	Set(ctx context.Context, category, key, value string, sensitive bool) (*model.Setting, error)
	SetBatch(ctx context.Context, settings []model.Setting) error
	List(ctx context.Context, category string) ([]*model.Setting, error)
	Delete(ctx context.Context, category, key string) error
}

// SettingDTO is the wire shape returned to API callers. Sensitive values
// are already masked here.
type SettingDTO struct {
	Category  string `json:"category"`
	Key       string `json:"key"`
	Value     string `json:"value"`
	Sensitive bool   `json:"sensitive"`
	UpdatedAt string `json:"updated_at"`
}

// Service is concurrency-safe. The cache uses a single RWMutex; the
// settings table is small (< 100 rows expected lifetime) so map-of-map
// + RWMutex outperforms a sync.Map for typical workloads.
type Service struct {
	repo Repo
	log  *slog.Logger

	mu    sync.RWMutex
	cache map[string]string // key = "category|key"
	// gen is bumped on every invalidation so a Get whose repo read raced
	// a write does not repopulate the cache with the pre-write value.
	gen uint64
}

// New builds the service. log may be nil.
func New(repo Repo, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		repo:  repo,
		log:   log.With(slog.String("component", "setting")),
		cache: make(map[string]string),
	}
}

func cacheKey(cat, key string) string { return cat + "|" + key }

// Get returns (value, found, error) for the (cat, key) pair. found=false
// means there is no row in the DB. An existing row whose value is empty still
// returns found=true so callers can use an empty value as an explicit override
// (for example, an empty LLM API key disables an env-configured provider).
//
// Cache hits short-circuit the DB call. errs.ErrNotFound from the repo is
// treated as found=false, not an error.
func (s *Service) Get(ctx context.Context, category, key string) (string, bool, error) {
	if category == "" || key == "" {
		return "", false, fmt.Errorf("%w: category/key required", errs.ErrInvalid)
	}
	ck := cacheKey(category, key)

	s.mu.RLock()
	v, ok := s.cache[ck]
	gen := s.gen
	s.mu.RUnlock()
	if ok {
		return v, true, nil
	}

	row, err := s.repo.Get(ctx, category, key)
	if err != nil {
		if errors.Is(err, errs.ErrNotFound) {
			return "", false, nil
		}
		return "", false, err
	}

	s.mu.Lock()
	if gen == s.gen {
		s.cache[ck] = row.Value
	}
	s.mu.Unlock()
	return row.Value, true, nil
}

// GetUncached reads a setting directly from the repo, bypassing the process
// cache. Use it for authorization/policy settings whose changes must apply on
// every manager instance immediately.
func (s *Service) GetUncached(ctx context.Context, category, key string) (string, bool, error) {
	row, err := s.repo.Get(ctx, category, key)
	if err != nil {
		if errors.Is(err, errs.ErrNotFound) {
			return "", false, nil
		}
		return "", false, err
	}
	return row.Value, true, nil
}

// DeviceFileWriteRoots reads the device-file write roots directly from the
// repo, bypassing the process cache. A write roots change is an authorization
// boundary: in a multi-manager deployment another instance's Set/Delete must
// apply to new file-manager calls on every manager, not only the one that
// handled the settings request.
func (s *Service) DeviceFileWriteRoots(ctx context.Context) (string, bool, error) {
	return s.GetUncached(ctx, model.CategoryPlatform, model.KeyDeviceFileWriteRoots)
}

// Set upserts (cat, key) -> value and invalidates the cache entry. The
// next Get re-loads from the DB, picking up the new value across goroutines.
func (s *Service) Set(ctx context.Context, category, key, value string, sensitive bool) error {
	if category == "" || key == "" {
		return fmt.Errorf("%w: category/key required", errs.ErrInvalid)
	}
	if err := validateSetting(category, key, value); err != nil {
		return err
	}
	if _, err := s.repo.Set(ctx, category, key, value, sensitive); err != nil {
		return err
	}
	s.mu.Lock()
	s.gen++
	delete(s.cache, cacheKey(category, key))
	s.mu.Unlock()
	s.log.Info("setting updated",
		slog.String("category", category),
		slog.String("key", key),
		slog.Bool("sensitive", sensitive),
	)
	return nil
}

// SetBatch atomically upserts a related group of settings and invalidates their
// cache entries only after the repository transaction commits. This keeps a
// validated LLM provider tuple from becoming a partially persisted hybrid when
// one field fails to write.
func (s *Service) SetBatch(ctx context.Context, settings []model.Setting) error {
	if len(settings) == 0 {
		return fmt.Errorf("%w: at least one setting required", errs.ErrInvalid)
	}
	for i := range settings {
		if settings[i].Category == "" || settings[i].Key == "" {
			return fmt.Errorf("%w: category/key required", errs.ErrInvalid)
		}
		if err := validateSetting(settings[i].Category, settings[i].Key, settings[i].Value); err != nil {
			return err
		}
	}
	if err := s.repo.SetBatch(ctx, settings); err != nil {
		return fmt.Errorf("set settings batch: %w", err)
	}

	s.mu.Lock()
	s.gen++
	for i := range settings {
		delete(s.cache, cacheKey(settings[i].Category, settings[i].Key))
	}
	s.mu.Unlock()
	s.log.Info("settings batch updated",
		slog.Int("count", len(settings)),
		slog.String("category", settings[0].Category),
	)
	return nil
}

func validateSetting(category, key, value string) error {
	switch category {
	case model.CategoryLLM:
		if strings.HasSuffix(key, "_context_windows") {
			var limits map[string]int
			if !isKnownLLMProvider(strings.TrimSuffix(key, "_context_windows")) || len(value) > 65536 || json.Unmarshal([]byte(value), &limits) != nil || limits == nil {
				return fmt.Errorf("%w: invalid context windows", errs.ErrInvalid)
			}
			if err := validateWindowLimits(limits); err != nil {
				return fmt.Errorf("%w: %v", errs.ErrInvalid, err)
			}
		}
		if strings.HasSuffix(key, "_reasoning_default") {
			provider := strings.TrimSuffix(key, "_reasoning_default")
			if _, err := decodeLLMDefault(provider, value); err != nil {
				return fmt.Errorf("%w: %v", errs.ErrInvalid, err)
			}
		}
		if strings.HasSuffix(key, "_reasoning_overrides") {
			if !isKnownLLMProvider(strings.TrimSuffix(key, "_reasoning_overrides")) {
				return fmt.Errorf("%w: unknown reasoning provider", errs.ErrInvalid)
			}
			if _, err := decodeReasoningOverrides(strings.TrimSuffix(key, "_reasoning_overrides"), value); err != nil {
				return fmt.Errorf("%w: %v", errs.ErrInvalid, err)
			}
		}
		return nil
	case model.CategoryPlatform:
		if key == model.KeyDeviceFileWriteRoots {
			return validateDeviceFileWriteRoots(value)
		}
		if key == model.KeyDeviceFileMaxUploadMB {
			return validateDeviceFileMaxUploadMB(value)
		}
		if key == model.KeyAutoAPMEnabled && value != "true" && value != "false" {
			return fmt.Errorf("%w: auto_apm_enabled must be true or false", errs.ErrInvalid)
		}
		return nil
	case model.CategoryWebSearch:
		return validateWebSearchSetting(key, value)
	case model.CategoryEmbedding:
		return validateEmbeddingSetting(key, value)
	case model.CategoryAgent:
		return validateAgentSetting(key, value)
	case model.CategoryObservability:
		return validateObservabilitySetting(key, value)
	case model.CategoryEdge:
		return validateEdgeSetting(key, value)
	case model.CategoryUpgrade:
		return validateUpgradeSetting(key, value)
	case model.CategoryInfraSync:
		return validateInfraSyncSetting(key, value)
	case model.CategoryAuth:
		return loginpolicy.Validate(key, value)
	default:
		return nil
	}
}

// maxUpgradeReleaseSources caps the ordered fallback list so a bad paste cannot
// turn one upgrade check into an unbounded number of outbound requests.
const maxUpgradeReleaseSources = 8

// validateUpgradeSetting guards the release feed used by Settings → Upgrade.
// Empty values clear the row and fall back to the env/default source.
func validateUpgradeSetting(key, value string) error {
	switch key {
	case model.KeyReleaseAPISources:
		sources := splitUpgradeSources(value)
		if len(sources) > maxUpgradeReleaseSources {
			return fmt.Errorf("%w: %s accepts at most %d URLs", errs.ErrInvalid, key, maxUpgradeReleaseSources)
		}
		for _, source := range sources {
			if err := validateReleaseURL(source, true); err != nil {
				return err
			}
		}
		return nil
	case model.KeyReleaseDownloadBase:
		return validateReleaseURL(value, false)
	default:
		return fmt.Errorf("%w: unsupported upgrade setting %q", errs.ErrInvalid, key)
	}
}

// splitUpgradeSources mirrors the service-layer parser: one URL per line
// (commas and semicolons also work), whitespace trimmed, duplicates removed.
func splitUpgradeSources(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\r' || r == '\t' || r == ' '
	})
	out := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if _, ok := seen[part]; ok {
			continue
		}
		seen[part] = struct{}{}
		out = append(out, part)
	}
	return out
}

// validateReleaseURL accepts an empty value (clear/fallback) or an absolute
// http(s) URL. Credentials, query strings, and fragments are rejected so they
// cannot leak through logs, error messages, or generated commands.
func validateReleaseURL(value string, requirePath bool) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	if len(value) > 512 {
		return fmt.Errorf("%w: release URL must be at most 512 characters", errs.ErrInvalid)
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return fmt.Errorf("%w: release URL must be absolute, e.g. https://mirror.example.com/latest.json", errs.ErrInvalid)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("%w: release URL must use http or https", errs.ErrInvalid)
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("%w: release URL must not contain credentials, query, or fragment", errs.ErrInvalid)
	}
	if requirePath && (parsed.Path == "" || parsed.Path == "/") {
		return fmt.Errorf("%w: release metadata URL must include a path", errs.ErrInvalid)
	}
	return nil
}

// validateEdgeSetting validates the Edge install entry points shown in the
// UI. Values are base URLs such as https://nexus-hilbert.example.com or
// https://10.0.0.10:8443; an empty value clears the setting so the UI falls
// back to the browser's current host.
func validateEdgeSetting(key, value string) error {
	switch key {
	case model.KeyEdgeInstallInternalURL, model.KeyEdgeInstallExternalURL:
		return validateInstallBaseURL(key, value)
	default:
		return fmt.Errorf("%w: unsupported edge setting %q", errs.ErrInvalid, key)
	}
}

// validateInstallBaseURL accepts empty (clear) or an absolute http(s) URL
// without userinfo, query, or fragment. Paths are rejected because the UI
// appends /install.sh and /edge/windows/... directly.
func validateInstallBaseURL(key, value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	if len(value) > 512 {
		return fmt.Errorf("%w: %s must be at most 512 characters", errs.ErrInvalid, key)
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return fmt.Errorf("%w: %s must be an absolute URL such as https://nexus-hilbert.example.com", errs.ErrInvalid, key)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("%w: %s must use http or https", errs.ErrInvalid, key)
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("%w: %s must not contain credentials, query, or fragment", errs.ErrInvalid, key)
	}
	if parsed.Path != "" && parsed.Path != "/" {
		return fmt.Errorf("%w: %s must not contain a path", errs.ErrInvalid, key)
	}
	return nil
}

func validateObservabilitySetting(key, value string) error {
	switch key {
	case model.KeyPrometheusRetentionTime, model.KeyLokiRetentionPeriod, model.KeyTempoBlockRetention:
		return validateBoundedUnit(key, value, "h", 24, 24*3650)
	case model.KeyPrometheusRetentionSize:
		return validateBoundedUnit(key, value, "GB", 1, 10240)
	default:
		return fmt.Errorf("%w: unsupported observability setting %q", errs.ErrInvalid, key)
	}
}

func validateBoundedUnit(key, value, unit string, min, max int) error {
	if !strings.HasSuffix(value, unit) {
		return fmt.Errorf("%w: %s must use %s", errs.ErrInvalid, key, unit)
	}
	n, err := strconv.Atoi(strings.TrimSuffix(value, unit))
	if err != nil || n < min || n > max {
		return fmt.Errorf("%w: %s must be between %d%s and %d%s", errs.ErrInvalid, key, min, unit, max, unit)
	}
	return nil
}

// SetIfAbsent writes only when the row does not already exist. Used at
// startup to seed env-derived values without clobbering operator edits
// from previous boots.
func (s *Service) SetIfAbsent(ctx context.Context, category, key, value string, sensitive bool) error {
	if value == "" {
		return nil
	}
	row, err := s.repo.Get(ctx, category, key)
	if err == nil && row != nil {
		return nil
	}
	if err != nil && !errors.Is(err, errs.ErrNotFound) {
		return err
	}
	return s.Set(ctx, category, key, value, sensitive)
}

// NetworkDiscoveryEnabled returns the platform-wide network discovery gate.
// Missing or malformed values resolve to enabled, matching the new-install
// default. An explicit false is the only opt-out, so an unavailable settings
// store cannot silently disable inventory collection.
func (s *Service) NetworkDiscoveryEnabled(ctx context.Context) bool {
	value, found, err := s.Get(ctx, model.CategoryPlatform, model.KeyNetworkDiscoveryEnabled)
	if err != nil {
		s.log.Warn("read network discovery setting", slog.Any("err", err))
		return true
	}
	if !found {
		return true
	}
	enabled, err := strconv.ParseBool(strings.TrimSpace(value))
	if err != nil {
		s.log.Warn("invalid network discovery setting; using enabled default", slog.String("value", value))
		return true
	}
	return enabled
}

// List returns all rows in the category, sensitive values masked.
func (s *Service) List(ctx context.Context, category string) ([]SettingDTO, error) {
	rows, err := s.repo.List(ctx, category)
	if err != nil {
		return nil, err
	}
	out := make([]SettingDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, SettingDTO{
			Category:  r.Category,
			Key:       r.Key,
			Value:     maskValue(r.Value, r.Sensitive),
			Sensitive: r.Sensitive,
			UpdatedAt: r.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z"),
		})
	}
	return out, nil
}

// Delete removes a row and invalidates the cache.
func (s *Service) Delete(ctx context.Context, category, key string) error {
	if err := s.repo.Delete(ctx, category, key); err != nil {
		return err
	}
	s.mu.Lock()
	s.gen++
	delete(s.cache, cacheKey(category, key))
	s.mu.Unlock()
	return nil
}

// InvalidateAll drops every cache entry. Currently unused; left exported
// because it is the natural escape hatch when an operator notices a stale
// value (e.g. after a manual DB edit).
func (s *Service) InvalidateAll() {
	s.mu.Lock()
	s.gen++
	s.cache = make(map[string]string)
	s.mu.Unlock()
}

// maskValue is the masking policy applied to sensitive list responses.
// Pattern: keep the first 4 + last 4 characters with "***" in between;
// values shorter than or equal to 8 chars are masked entirely.
func maskValue(v string, sensitive bool) string {
	if !sensitive {
		return v
	}
	if v == "" {
		return ""
	}
	if len(v) <= 8 {
		return strings.Repeat("*", len(v))
	}
	return v[:4] + "***" + v[len(v)-4:]
}

// validateInfraSyncSetting guards the Settings → Infrastructure sync form.
// The connector treats a missing row as "use env/defaults", so an explicit
// empty model mapping is rejected while invalid booleans/intervals fail loudly.
func validateInfraSyncSetting(key, value string) error {
	switch key {
	case model.KeyInfraSyncEnabled, model.KeyInfraSyncDryRun:
		if value != "true" && value != "false" {
			return fmt.Errorf("%w: %s must be true or false", errs.ErrInvalid, key)
		}
		return nil
	case model.KeyInfraSyncIntervalSeconds:
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n < 10 || n > 86400 {
			return fmt.Errorf("%w: %s must be an integer between 10 and 86400", errs.ErrInvalid, key)
		}
		return nil
	case model.KeyInfraSyncDeviceModel, model.KeyInfraSyncK8sClusterModel, model.KeyInfraSyncK8sNodeModel:
		value = strings.TrimSpace(value)
		if value == "" || len(value) > 64 {
			return fmt.Errorf("%w: %s must be 1-64 characters", errs.ErrInvalid, key)
		}
		for _, r := range value {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
				continue
			}
			return fmt.Errorf("%w: %s must contain only letters, digits, underscores or hyphens", errs.ErrInvalid, key)
		}
		return nil
	case model.KeyInfraSyncSources:
		if len(value) > 64<<10 {
			return fmt.Errorf("%w: sources is too large", errs.ErrInvalid)
		}
		var sources []infrasyncspec.SourceMapping
		if err := json.Unmarshal([]byte(value), &sources); err != nil {
			return fmt.Errorf("%w: sources must be a JSON array: %v", errs.ErrInvalid, err)
		}
		if err := infrasyncspec.ValidateSources(infrasyncspec.NormalizeSources(sources)); err != nil {
			return err
		}
		return nil
	default:
		return fmt.Errorf("%w: unsupported infra_sync setting %q", errs.ErrInvalid, key)
	}
}

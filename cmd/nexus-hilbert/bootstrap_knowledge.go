package main

import (
	"context"
	"log/slog"
	"strconv"
	"strings"

	managerbizknowledge "github.com/abelit/nexus-hilbert/internal/manager/biz/knowledge"
	managerbizsetting "github.com/abelit/nexus-hilbert/internal/manager/biz/setting"
	managerknowledgedata "github.com/abelit/nexus-hilbert/internal/manager/data/knowledge/store"
	"github.com/abelit/nexus-hilbert/internal/pkg/config"
	"github.com/abelit/nexus-hilbert/internal/pkg/embedding"
	"github.com/abelit/nexus-hilbert/internal/pkg/envcompat"
	"github.com/abelit/nexus-hilbert/internal/pkg/qdrantx"
)

type knowledgeModule struct {
	embErr            error
	qdrantURL         string
	knowledgeUC       *managerbizknowledge.Usecase
	embeddingResolver *managerbizsetting.EmbeddingResolver
}

// embeddingEnvDefaults preserves the legacy NEXUS_HILBERT_EMBEDDING_* env
// fallback chain while allowing system_settings.embedding.* to override it.
func embeddingEnvDefaults(cfg *config.Config) managerbizsetting.EmbeddingEnvDefaults {
	provider := strings.ToLower(strings.TrimSpace(envcompat.Get("EMBEDDING_PROVIDER")))
	switch provider {
	case "fastembed", "onnx":
		provider = "local"
	case "":
		provider = "openai"
	}
	modelName := strings.TrimSpace(envcompat.Get("EMBEDDING_MODEL"))
	if modelName == "" {
		if provider == "local" {
			modelName = "bge-small-zh-v1.5"
		} else {
			modelName = "text-embedding-3-small"
		}
	}
	apiKey := envcompat.Get("EMBEDDING_API_KEY")
	if apiKey == "" {
		apiKey = cfg.OpenAI.APIKey
	}
	baseURL := envcompat.Get("EMBEDDING_BASE_URL")
	if baseURL == "" {
		baseURL = cfg.OpenAI.BaseURL
	}
	dim := 0
	if v := envcompat.Get("EMBEDDING_DIM"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			dim = n
		}
	}
	if dim == 0 && provider != "local" {
		dim = 1536
	}
	return managerbizsetting.EmbeddingEnvDefaults{
		Provider: provider,
		BaseURL:  baseURL,
		APIKey:   apiKey,
		Model:    modelName,
		Dim:      dim,
	}
}

func bootstrapKnowledge(rootCtx context.Context, cfg *config.Config, log *slog.Logger, storage *storageModule, settings *settingsModule, telemetry *telemetryModule, aiops *aiopsModule) *knowledgeModule {
	// Knowledge base + git-repo integration (RAG Phase-1). Wire BEFORE
	// buildAIOpsRuntime so the BaseTool bag picks up query_knowledge —
	// SetKnowledgeSearcher only affects subsequent BuildBaseTools calls.
	if err := managerknowledgedata.Migrate(storage.db); err != nil {
		log.Error("knowledge: migrate failed", slog.Any("err", err))
	}
	knowledgeRepo := managerknowledgedata.New(storage.db)
	telemetry.apmService.WithRepositoryBindings(settings.settingSvc, knowledgeRepo)
	// Embedding provider is DB-configurable (Settings → Models) with the
	// legacy NEXUS_HILBERT_EMBEDDING_* env values as fallbacks. The dynamic
	// runtime rebuilds when settings change; missing config keeps read paths
	// enabled and gates writes until an administrator saves a verified model.
	embeddingDefaults := embeddingEnvDefaults(cfg)
	embeddingResolver := managerbizsetting.NewEmbeddingResolver(settings.settingSvc, embeddingDefaults)
	fallbackDim := embeddingDefaults.Dim
	if fallbackDim <= 0 {
		fallbackDim = 1536
	}
	embedBearer := embedding.NewDynamic(embeddingResolver, fallbackDim, log.With(slog.String("comp", "embedding")))
	var embErr error
	if _, err := embedBearer.Current(rootCtx); err != nil {
		embErr = err
		log.Warn("knowledge: embedder unavailable — reads enabled, writes disabled",
			slog.Any("err", err))
	}
	qdrantURL := envcompat.Get("QDRANT_URL")
	if qdrantURL == "" {
		qdrantURL = "http://qdrant:6333"
	}
	var knowledgeUC *managerbizknowledge.Usecase
	{
		qdrantClient := qdrantx.New(qdrantURL, log.With(slog.String("comp", "qdrant")))
		// The dynamic embedder is always wired: unconfigured writes fail with
		// ErrNotWiredYet while read paths stay available, and saving verified
		// settings unblocks writes without restarting the manager.
		uc, kErr := managerbizknowledge.New(rootCtx, knowledgeRepo, qdrantClient, embedBearer,
			envcompat.Get("KNOWLEDGE_REPO_DIR"),
			log.With(slog.String("comp", "knowledge")))
		if kErr != nil {
			log.Warn("knowledge: usecase build failed", slog.Any("err", kErr))
		} else {
			knowledgeUC = uc
			go knowledgeUC.RunAutoSync(rootCtx)
			aiops.toolsReg.SetKnowledgeSearcher(knowledgeUC)
			telemetry.apmService.WithSourceRevisions(knowledgeUC)
			// GitHub-PAT-via-GIT_ASKPASS resolver wiring
			// removed. SSH-style repos use ssh_identities; HTTPS auth
			// returns in P3 via credential.helper.
			// Built-in vault seed (ADR-029) — default-on, source fixed to
			// the public github.com/ongridio/vault with the embedded
			// snapshot as the offline fallback. The source is NOT operator-
			// configurable: the old NEXUS_HILBERT_BUILTIN_VAULT_URL "point it at a
			// git mirror" path was removed because it registered the vault as
			// a knowledge_repos row and leaked it into the 代码仓库 / Repos
			// list — Repos is for user code the Agent analyzes, never platform
			// content. Set NEXUS_HILBERT_BUILTIN_VAULT_SEED=off to skip seeding (tests).
			//
			// Why default-on: empty knowledge bases at first boot were
			// repeatedly mistaken for "RAG broke" — the operator expects at
			// least the platform playbooks to be there. The background sync
			// (cloud clone, embedded fallback) must not stall the HTTP
			// listener, so it runs in a goroutine and only when the vault
			// isn't already indexed. The Knowledge page "云端同步" button
			// re-runs the same SyncBuiltinVault path on demand.
			if seed := strings.TrimSpace(envcompat.Get("BUILTIN_VAULT_SEED")); seed == "-" || strings.EqualFold(seed, "off") {
				log.Info("knowledge: built-in vault seed disabled via env")
			} else {
				// Migrate away any legacy vault repo row (pre-ADR-029 installs
				// seeded the vault AS a repo) so it stops lingering in Repos.
				if purged, pErr := knowledgeUC.PurgeBuiltinVaultRepo(rootCtx); pErr != nil {
					log.Warn("knowledge: purge legacy vault repo", slog.Any("err", pErr))
				} else if purged {
					log.Info("knowledge: migrated built-in vault off the repos table")
				}
				go knowledgeUC.SeedBuiltinVaultAtBoot(log)
			}
		}
	}

	embeddingConfig := managerbizsetting.NewEmbeddingConfigurationService(settings.settingSvc)
	var guard managerbizsetting.EmbeddingDimensionGuard
	if knowledgeUC != nil {
		guard = knowledgeUC
	}
	embeddingConfig.SetEmbeddingRuntime(guard, embedBearer)
	if telemetry.integrationHandler != nil {
		telemetry.integrationHandler.SetEmbeddingProbe(embeddingConfig)
	}

	return &knowledgeModule{
		embErr:            embErr,
		qdrantURL:         qdrantURL,
		knowledgeUC:       knowledgeUC,
		embeddingResolver: embeddingResolver,
	}
}

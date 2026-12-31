// Command nexus-hilbert-cmdb is the standalone CMDB service. It owns the CMDB
// schema migrations, serves /api/v1/cmdb/*, and verifies the same bearer
// tokens the manager issues.
package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"golang.org/x/sync/errgroup"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	cmdbcitypebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/citype"
	cmdbdiscoverybiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/discovery"
	cmdbfilebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/file"
	cmdbdata "github.com/abelit/nexus-hilbert/internal/cmdb/data"
	cistore "github.com/abelit/nexus-hilbert/internal/cmdb/data/ci/store"
	cmdbcitypedata "github.com/abelit/nexus-hilbert/internal/cmdb/data/citype/store"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/auth"
	"github.com/abelit/nexus-hilbert/internal/pkg/config"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
	"github.com/abelit/nexus-hilbert/internal/pkg/envcompat"
	"github.com/abelit/nexus-hilbert/internal/pkg/httpserver"
	"github.com/abelit/nexus-hilbert/internal/pkg/logger"
	"github.com/abelit/nexus-hilbert/internal/pkg/prom"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
	"github.com/abelit/nexus-hilbert/internal/pkg/tracing"
)

// version is overwritten at build time via -ldflags.
var version = "dev"

const (
	defaultHTTPAddr    = ":8082"
	defaultMetricsAddr = ":9102"
)

func main() {
	var resilience, cacheCatalogue, repairAccountRule bool
	var cleanupRelations, cleanupLegacyK8sRelations, dryRun, skipMigrations, planRelationSplit, splitRelations, ensureVocabulary, ensureAIOpsModels, ensureBuiltinModels, ensureBuiltinChoices, backfillModelAliases, backfillModelUUIDs, normalizeModelIdentity, checkSchemaCompatibility, planHostMapping, planCacheMigration, applyCacheMigration, promoteCacheStandalone, deleteCacheLegacy, applyHostMapping, migrateHostAttributeTypes, planServiceLayers, applyServiceLayers, classifyService, applyServiceEdges, rollbackServiceLayers, planDeploymentGroups, applyDeploymentGroups, planServiceGovernance, applyServiceGovernance, planServiceResidual, applyServiceResidual, planServiceCompletion, applyServiceCompletion, planLegacyRelationCompletion, applyLegacyRelationCompletion, planLegacyModelRetirement, applyLegacyModelRetirement, planChoiceRepair, applyChoiceRepair, sweepShortLived, qualityReport, qualityFindings, failOnFindings, cleanupAccessAudits bool
	var serviceDecisionsPath, ingestCallEdgesPath, importExamplesPath string
	var hostKindOverridesArg, platformTypeOverridesArg string
	auditRetentionDays := 0
	tenantID := tenantctx.DefaultTenantID
	olderThan := cibiz.DefaultShortLivedTTL
	args := os.Args[1:]
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "--older-than":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "--older-than requires a duration (for example 24h)")
				os.Exit(1)
			}
			d, err := time.ParseDuration(args[i+1])
			if err != nil || d <= 0 {
				fmt.Fprintln(os.Stderr, "--older-than must be a positive duration")
				os.Exit(1)
			}
			olderThan = d
			i++
		case "--sweep-short-lived":
			sweepShortLived = true
		case "--quality-report":
			qualityReport = true
		case "--quality-findings":
			qualityFindings = true
		case "--cleanup-access-audits":
			cleanupAccessAudits = true
		case "--tenant-id":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "--tenant-id requires a tenant id")
				os.Exit(1)
			}
			tenantID = strings.TrimSpace(args[i+1])
			i++
		case "--audit-retention-days":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "--audit-retention-days requires a positive number of days")
				os.Exit(1)
			}
			days, err := strconv.Atoi(args[i+1])
			if err != nil || days <= 0 || days > 36500 {
				fmt.Fprintln(os.Stderr, "--audit-retention-days must be an integer between 1 and 36500")
				os.Exit(1)
			}
			auditRetentionDays = days
			i++
		case "--fail-on-findings":
			failOnFindings = true
		case "--skip-migrations":
			skipMigrations = true
		case "-h", "--help":
			printUsage()
			return
		case "--service-decisions":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "--service-decisions requires a file path")
				os.Exit(1)
			}
			serviceDecisionsPath = args[i+1]
			i++
		case "--ingest-call-edges":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "--ingest-call-edges requires a file path")
				os.Exit(1)
			}
			ingestCallEdgesPath = args[i+1]
			i++
		case "--import-examples":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "--import-examples requires a fixture file path")
				os.Exit(1)
			}
			importExamplesPath = args[i+1]
			i++
		case "--version", "-v":
			fmt.Fprintf(os.Stdout, "nexus-hilbert-cmdb %s\n", version)
			return
		case "--healthcheck":
			addr := strings.TrimSpace(envcompat.Get("HTTP_ADDR"))
			if addr == "" {
				addr = defaultHTTPAddr
			}
			if err := runHealthcheck(addr, 3*time.Second); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		case "--cleanup-relations":
			cleanupRelations = true
		case "--dry-run":
			dryRun = true
		case "--plan-relation-split":
			planRelationSplit = true
		case "--split-relations":
			splitRelations = true
		case "--ensure-relation-vocabulary":
			ensureVocabulary = true
		case "--ensure-aiops-models":
			ensureAIOpsModels = true
		case "--with-resilience":
			resilience = true
		case "--with-cache":
			cacheCatalogue = true
		case "--repair-account-rule-145":
			repairAccountRule = true
		case "--ensure-builtin-models":
			ensureBuiltinModels = true
		case "--cleanup-legacy-k8s-relations":
			cleanupLegacyK8sRelations = true
		case "--ensure-builtin-choices":
			ensureBuiltinChoices = true
		case "--backfill-model-aliases":
			backfillModelAliases = true
		case "--backfill-model-uuids":
			backfillModelUUIDs = true
		case "--normalize-model-identity":
			normalizeModelIdentity = true
		case "--check-schema-compatibility":
			checkSchemaCompatibility = true
		case "--plan-host-mapping":
			planHostMapping = true
		case "--plan-cache-migration":
			planCacheMigration = true
		case "--apply-cache-migration":
			applyCacheMigration = true
		case "--promote-cache-standalone":
			promoteCacheStandalone = true
		case "--delete-cache-legacy":
			deleteCacheLegacy = true
		case "--apply-host-mapping":
			applyHostMapping = true
		case "--host-kind-overrides":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "--host-kind-overrides requires ci_id=kind pairs")
				os.Exit(1)
			}
			hostKindOverridesArg = args[i+1]
			i++
		case "--platform-type-overrides":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "--platform-type-overrides requires ci_id=type pairs")
				os.Exit(1)
			}
			platformTypeOverridesArg = args[i+1]
			i++
		case "--migrate-host-attribute-types":
			migrateHostAttributeTypes = true
		case "--plan-service-layers":
			planServiceLayers = true
		case "--apply-service-layers":
			applyServiceLayers = true
		case "--classify-service":
			classifyService = true
		case "--apply-service-edges":
			applyServiceEdges = true
		case "--rollback-service-layers":
			rollbackServiceLayers = true
		case "--plan-deployment-groups":
			planDeploymentGroups = true
		case "--apply-deployment-groups":
			applyDeploymentGroups = true
		case "--plan-service-governance":
			planServiceGovernance = true
		case "--apply-service-governance":
			applyServiceGovernance = true
		case "--plan-service-residual-relations":
			planServiceResidual = true
		case "--apply-service-residual-relations":
			applyServiceResidual = true
		case "--plan-service-relation-completion":
			planServiceCompletion = true
		case "--apply-service-relation-completion":
			applyServiceCompletion = true
		case "--plan-legacy-relation-completion":
			planLegacyRelationCompletion = true
		case "--apply-legacy-relation-completion":
			applyLegacyRelationCompletion = true
		case "--plan-legacy-model-retirement":
			planLegacyModelRetirement = true
		case "--apply-legacy-model-retirement":
			applyLegacyModelRetirement = true
		case "--plan-choice-repair":
			planChoiceRepair = true
		case "--apply-choice-repair":
			applyChoiceRepair = true
		default:
			switch {
			case strings.HasPrefix(arg, "--service-decisions="):
				serviceDecisionsPath = strings.TrimPrefix(arg, "--service-decisions=")
			case strings.HasPrefix(arg, "--ingest-call-edges="):
				ingestCallEdgesPath = strings.TrimPrefix(arg, "--ingest-call-edges=")
			case strings.HasPrefix(arg, "--import-examples="):
				importExamplesPath = strings.TrimPrefix(arg, "--import-examples=")
			case strings.HasPrefix(arg, "--host-kind-overrides="):
				hostKindOverridesArg = strings.TrimPrefix(arg, "--host-kind-overrides=")
			case strings.HasPrefix(arg, "--platform-type-overrides="):
				platformTypeOverridesArg = strings.TrimPrefix(arg, "--platform-type-overrides=")
			case strings.HasPrefix(arg, "--tenant-id="):
				tenantID = strings.TrimSpace(strings.TrimPrefix(arg, "--tenant-id="))
			case strings.HasPrefix(arg, "--audit-retention-days="):
				days, err := strconv.Atoi(strings.TrimPrefix(arg, "--audit-retention-days="))
				if err != nil || days <= 0 || days > 36500 {
					fmt.Fprintln(os.Stderr, "--audit-retention-days must be an integer between 1 and 36500")
					os.Exit(1)
				}
				auditRetentionDays = days
			default:
				fmt.Fprintf(os.Stderr, "unknown option: %s (try --help)\n", arg)
				os.Exit(1)
			}
		}
	}
	if classifyService && !applyServiceLayers {
		fmt.Fprintln(os.Stderr, "--classify-service is only valid with --apply-service-layers")
		os.Exit(1)
	}
	if serviceDecisionsPath != "" && !applyServiceLayers {
		fmt.Fprintln(os.Stderr, "--service-decisions is only valid with --apply-service-layers")
		os.Exit(1)
	}
	if dryRun && !cleanupRelations && !cleanupLegacyK8sRelations && !splitRelations && !ensureVocabulary && !applyServiceLayers && !applyServiceEdges && !rollbackServiceLayers && !applyDeploymentGroups && !applyServiceGovernance && !applyServiceResidual && !applyServiceCompletion && !applyLegacyRelationCompletion && !applyLegacyModelRetirement && !planChoiceRepair && !applyChoiceRepair && !applyCacheMigration && !promoteCacheStandalone && !deleteCacheLegacy && !sweepShortLived && !cleanupAccessAudits && !migrateHostAttributeTypes && !ensureBuiltinChoices && !backfillModelAliases && !backfillModelUUIDs && !normalizeModelIdentity && !applyHostMapping && ingestCallEdgesPath == "" && importExamplesPath == "" {
		fmt.Fprintln(os.Stderr, "--dry-run is only valid with --cleanup-relations, --split-relations, --ensure-relation-vocabulary, --apply-service-layers, --apply-service-edges, --rollback-service-layers, --plan-deployment-groups, --apply-deployment-groups, --plan-service-governance, --apply-service-governance, --plan-service-residual-relations, --apply-service-residual-relations, --apply-service-relation-completion, --apply-legacy-relation-completion, --apply-legacy-model-retirement, --plan-choice-repair, --apply-choice-repair, --apply-cache-migration, --promote-cache-standalone, --delete-cache-legacy, --sweep-short-lived, --cleanup-access-audits, --migrate-host-attribute-types, --ensure-builtin-choices, --backfill-model-aliases, --backfill-model-uuids, --normalize-model-identity, --apply-host-mapping, --ingest-call-edges or --import-examples")
		os.Exit(1)
	}
	commands := 0
	for _, on := range []bool{cleanupRelations, cleanupLegacyK8sRelations, splitRelations, planRelationSplit, ensureVocabulary, ensureAIOpsModels, ensureBuiltinModels, ensureBuiltinChoices, backfillModelAliases, backfillModelUUIDs, normalizeModelIdentity, planHostMapping, planCacheMigration, applyCacheMigration, promoteCacheStandalone, deleteCacheLegacy, applyHostMapping, migrateHostAttributeTypes, planServiceLayers, applyServiceLayers, applyServiceEdges, rollbackServiceLayers, planDeploymentGroups, applyDeploymentGroups, planServiceGovernance, applyServiceGovernance, planServiceResidual, applyServiceResidual, planServiceCompletion, applyServiceCompletion, planLegacyRelationCompletion, applyLegacyRelationCompletion, planLegacyModelRetirement, applyLegacyModelRetirement, planChoiceRepair, applyChoiceRepair, sweepShortLived, qualityReport, qualityFindings, cleanupAccessAudits, checkSchemaCompatibility, ingestCallEdgesPath != "", importExamplesPath != ""} {
		if on {
			commands++
		}
	}
	if commands > 1 {
		fmt.Fprintln(os.Stderr, "choose one of --cleanup-relations, --cleanup-legacy-k8s-relations, --split-relations, --plan-relation-split, --ensure-relation-vocabulary, --ensure-aiops-models, --ensure-builtin-models, --ensure-builtin-choices, --backfill-model-aliases, --backfill-model-uuids, --normalize-model-identity, --plan-host-mapping, --plan-cache-migration, --apply-cache-migration, --promote-cache-standalone, --delete-cache-legacy, --apply-host-mapping, --migrate-host-attribute-types, --plan-service-layers, --apply-service-layers, --apply-service-edges, --rollback-service-layers, --plan-deployment-groups, --apply-deployment-groups, --plan-service-governance, --apply-service-governance, --plan-service-residual-relations, --apply-service-residual-relations, --apply-service-relation-completion, --plan-legacy-relation-completion, --apply-legacy-relation-completion, --plan-legacy-model-retirement, --apply-legacy-model-retirement, --plan-choice-repair, --apply-choice-repair, --sweep-short-lived, --quality-report, --quality-findings, --cleanup-access-audits, --check-schema-compatibility, --ingest-call-edges")
		os.Exit(1)
	}
	if auditRetentionDays > 0 && !cleanupAccessAudits {
		fmt.Fprintln(os.Stderr, "--audit-retention-days is only valid with --cleanup-access-audits")
		os.Exit(1)
	}
	if !tenantctx.ValidID(tenantID) && tenantID != tenantctx.DefaultTenantID {
		fmt.Fprintln(os.Stderr, "--tenant-id must contain only letters, digits, '.', '_', ':' or '-' and be at most 64 characters")
		os.Exit(1)
	}
	if failOnFindings && !qualityFindings {
		fmt.Fprintln(os.Stderr, "--fail-on-findings is only valid with --quality-findings")
		os.Exit(1)
	}
	if (hostKindOverridesArg != "" || platformTypeOverridesArg != "") && !applyHostMapping {
		fmt.Fprintln(os.Stderr, "--host-kind-overrides/--platform-type-overrides are only valid with --apply-host-mapping")
		os.Exit(1)
	}
	hostKinds, err := parseHostMappingOverrides(hostKindOverridesArg, "host_kind", validHostKindOverride)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	platformTypes, err := parseHostMappingOverrides(platformTypeOverridesArg, "platform_type", validPlatformTypeOverride)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if (resilience && !ensureAIOpsModels) || (cacheCatalogue && !ensureAIOpsModels) || (repairAccountRule && !resilience && !cacheCatalogue) || (ensureAIOpsModels && dryRun) {
		fmt.Fprintln(os.Stderr, "use --ensure-aiops-models [--with-resilience] [--with-cache] [--repair-account-rule-145] without --dry-run")
		os.Exit(1)
	}
	if skipMigrations {
		readOnly := qualityReport || qualityFindings || checkSchemaCompatibility ||
			planHostMapping || planCacheMigration || planRelationSplit || planServiceLayers || planDeploymentGroups || planServiceGovernance || planServiceResidual || planServiceCompletion || planLegacyRelationCompletion || planLegacyModelRetirement || ((applyLegacyRelationCompletion || applyLegacyModelRetirement || applyCacheMigration || promoteCacheStandalone || deleteCacheLegacy) && dryRun) || planChoiceRepair ||
			(sweepShortLived && dryRun) || (cleanupAccessAudits && dryRun) ||
			(migrateHostAttributeTypes && dryRun) || (ensureBuiltinChoices && dryRun) || (cleanupLegacyK8sRelations && dryRun) || (backfillModelAliases && dryRun) || (backfillModelUUIDs && dryRun) || (normalizeModelIdentity && dryRun) || (applyHostMapping && dryRun) || importExamplesPath != ""
		if !readOnly {
			fmt.Fprintln(os.Stderr, "--skip-migrations is only valid with --quality-report, --quality-findings, --check-schema-compatibility, --plan-host-mapping, --plan-cache-migration, --apply-cache-migration --dry-run, --promote-cache-standalone --dry-run, --delete-cache-legacy --dry-run, --plan-relation-split, --plan-service-layers, --plan-legacy-relation-completion, --plan-legacy-model-retirement, --plan-choice-repair, --sweep-short-lived --dry-run, --cleanup-access-audits --dry-run, --migrate-host-attribute-types --dry-run, --ensure-builtin-choices --dry-run, --cleanup-legacy-k8s-relations --dry-run, --backfill-model-aliases --dry-run, --backfill-model-uuids --dry-run, --normalize-model-identity --dry-run, --apply-host-mapping --dry-run, --apply-legacy-relation-completion --dry-run, --apply-legacy-model-retirement --dry-run, or --import-examples")
			os.Exit(1)
		}
	}

	// The standalone binary's defaults are its own ports, not the manager's
	// :8080/:9100. Setting them before config.Load keeps a bare `./nexus-hilbert-cmdb`
	// and `--healthcheck` (which reads the same env) on the same address.
	if strings.TrimSpace(envcompat.Get("HTTP_ADDR")) == "" {
		_ = os.Setenv("NEXUS_HILBERT_HTTP_ADDR", defaultHTTPAddr)
	}
	if strings.TrimSpace(envcompat.Get("METRICS_ADDR")) == "" {
		_ = os.Setenv("NEXUS_HILBERT_METRICS_ADDR", defaultMetricsAddr)
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config load: %v\n", err)
		os.Exit(1)
	}

	log := logger.WithService(logger.New(slog.LevelInfo), "nexus-hilbert-cmdb")
	// cmdbdata.Migrate uses slog.Default() for schema-lineage messages; make
	// those lines carry the same service/JSON shape as the rest of the process.
	slog.SetDefault(log)
	log.Info("configuration loaded",
		slog.String("http_addr", cfg.HTTPAddr),
		slog.String("metrics_addr", cfg.MetricsAddr),
		slog.String("version", version))

	rootCtx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	rootCtx = tenantctx.With(rootCtx, tenantctx.Tenant{TenantID: tenantID})

	otelEndpoint := strings.TrimSpace(envcompat.Get("OTEL_ENDPOINT"))
	if otelEndpoint == "" {
		otelEndpoint = "tempo:4318"
	}
	otelSamplingRatio := 1.0
	if raw := strings.TrimSpace(envcompat.Get("OTEL_SAMPLING_RATIO")); raw != "" {
		ratio, parseErr := strconv.ParseFloat(raw, 64)
		if parseErr != nil || math.IsNaN(ratio) || ratio < 0 || ratio > 1 {
			log.Warn("tracing: invalid sampling ratio, using 1.0", slog.String("value", raw))
		} else {
			otelSamplingRatio = ratio
		}
	}
	otelShutdown, err := tracing.Init(rootCtx, tracing.Config{
		ServiceName:      "nexus-hilbert-cmdb",
		ServiceNamespace: "nexus-hilbert",
		Environment:      "internal",
		Endpoint:         otelEndpoint,
		Insecure:         true,
		SamplingRatio:    otelSamplingRatio,
	})
	if err != nil {
		// tracing.Init returns a nil shutdown on its error paths; registering a
		// defer that calls it would panic during ordinary shutdown.
		log.Warn("tracing: init failed (continuing without OTel)", slog.Any("err", err))
	} else {
		defer func() {
			shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer shutdownCancel()
			_ = otelShutdown(shutdownCtx)
		}()
	}

	db, err := dbx.Open(cfg.DB, log)
	if err != nil {
		fatal(log, "open database", err)
	}

	// The CMDB service is the ONLY owner of these migrations. The manager no
	// longer calls cmdbdata.Migrate; keeping it out of the manager also keeps
	// two processes from AutoMigrating the same schema at once.
	if skipMigrations {
		log.Info("cmdb schema migrations skipped", slog.Bool("skip_migrations", true))
	} else if err := dbx.RunMigrationsLocked(rootCtx, db, 60*time.Second, log, cmdbdata.Migrate); err != nil {
		fatal(log, "run cmdb migrations", err)
	}

	// The Phase 2 relation cleanup is an EXPLICIT operator command, not a
	// startup side effect. It prints a JSON report; --dry-run skips the edge
	// writes, though the migrations above still ran.
	if cleanupRelations {
		report, err := cistore.CleanupRelations(rootCtx, db, dryRun)
		if err != nil {
			fatal(log, "cleanup relations", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode cleanup report", err)
		}
		return
	}
	if splitRelations {
		report, err := cistore.ApplyRelationSplit(rootCtx, db, dryRun)
		if err != nil {
			fatal(log, "split relations", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode split report", err)
		}
		return
	}
	if planRelationSplit {
		report, err := cistore.PlanRelationSplit(rootCtx, db)
		if err != nil {
			fatal(log, "plan relation split", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode relation split plan", err)
		}
		return
	}
	// Choice label normalization is an explicit operator command: plan prints
	// every unambiguous rewrite plus unmatched/ambiguous values; apply writes
	// the code back through the ordinary CI update path and updates the
	// props_json snapshot. Both are idempotent.
	if planChoiceRepair || applyChoiceRepair {
		citypeUC := cmdbcitypebiz.NewUsecase(cmdbcitypedata.NewRepo(db), log)
		ciRepo := cistore.NewRepo(db)
		ciUC := cibiz.NewUsecase(ciRepo, cmdbcitypebiz.NewCIResolver(citypeUC), log).
			WithChoiceRepair(ciRepo)
		report, err := ciUC.RepairChoiceValues(rootCtx, cibiz.ChoiceRepairInput{
			DryRun: planChoiceRepair || dryRun,
		})
		if err != nil {
			fatal(log, "repair choice values", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode choice repair report", err)
		}
		if len(report.Failed) > 0 {
			fmt.Fprintf(os.Stderr, "choice repair: %d CI write(s) failed\n", len(report.Failed))
			os.Exit(1)
		}
		return
	}
	// The host/platform mapping plan is read-only: it reports legacy server,
	// vserver, host and platform identifiers, conflicts and review items; it
	// never writes a CI or external identity.
	if planCacheMigration {
		report, err := cistore.PlanCacheMigration(rootCtx, db)
		if err != nil {
			fatal(log, "plan cache migration", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode cache migration plan", err)
		}
		return
	}
	if applyCacheMigration {
		report, err := cistore.ApplyCacheMigration(rootCtx, db, dryRun)
		if err != nil {
			fatal(log, "apply cache migration", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode cache migration apply report", err)
		}
		return
	}
	if promoteCacheStandalone {
		report, err := cistore.PromoteStandaloneCacheToClusters(rootCtx, db, dryRun)
		if err != nil {
			fatal(log, "promote standalone cache", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode standalone cache promotion report", err)
		}
		return
	}
	if deleteCacheLegacy {
		report, err := cistore.DeleteCacheLegacy(rootCtx, db, dryRun)
		if err != nil {
			fatal(log, "delete cache legacy", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode cache legacy delete report", err)
		}
		return
	}
	if planHostMapping {
		report, err := cistore.PlanHostMapping(rootCtx, db)
		if err != nil {
			fatal(log, "plan host mapping", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode host mapping plan", err)
		}
		return
	}
	if normalizeModelIdentity {
		report, err := cistore.NormalizeModelIdentity(rootCtx, db, dryRun)
		if err != nil {
			fatal(log, "normalize model identity", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode model identity report", err)
		}
		return
	}
	if backfillModelUUIDs {
		report, err := cistore.BackfillModelUUIDs(rootCtx, db, dryRun)
		if err != nil {
			fatal(log, "backfill model uuids", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode model uuid report", err)
		}
		return
	}

	if backfillModelAliases {
		report, err := cistore.BackfillModelAliases(rootCtx, db, dryRun)
		if err != nil {
			fatal(log, "backfill model aliases", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode model alias report", err)
		}
		return
	}

	// Explicit operator migration for the two host byte-count attributes whose
	// production dictionary entries predate the numeric contract. Dry-run
	// validates every value without writing; apply moves the EAV rows and
	// updates the dictionary type in one transaction.
	if migrateHostAttributeTypes {
		report, err := cistore.MigrateHostAttributeTypes(rootCtx, db, dryRun)
		if err != nil {
			fatal(log, "migrate host attribute types", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode host attribute migration report", err)
		}
		return
	}

	// Explicit legacy host/platform mapping apply. Dry-run runs the whole
	// mapping in a transaction and rolls it back; apply materializes host and
	// platform CIs, legacy external identities and mirrored relations.
	if applyHostMapping {
		report, err := cistore.ApplyHostMapping(rootCtx, db, dryRun, cistore.HostMappingApplyOptions{
			HostKinds: hostKinds, PlatformTypes: platformTypes,
		})
		if err != nil {
			fatal(log, "apply host mapping", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode host mapping apply report", err)
		}
		return
	}

	// The quality report is a read-only aggregate snapshot for AIOps
	// governance dashboards and periodic inspections.
	if qualityReport {
		citypeUC := cmdbcitypebiz.NewUsecase(cmdbcitypedata.NewRepo(db), log)
		ciRepo := cistore.NewRepo(db)
		ciUC := cibiz.NewUsecase(ciRepo, cmdbcitypebiz.NewCIResolver(citypeUC), log)
		report, err := ciUC.QualityReport(rootCtx)
		if err != nil {
			fatal(log, "quality report", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode quality report", err)
		}
		return
	}
	// Threshold-evaluated quality findings: same read-only report as the HTTP
	// findings endpoint, with optional non-zero exit for cron/CI gating.
	if qualityFindings {
		citypeUC := cmdbcitypebiz.NewUsecase(cmdbcitypedata.NewRepo(db), log)
		ciRepo := cistore.NewRepo(db)
		ciUC := cibiz.NewUsecase(ciRepo, cmdbcitypebiz.NewCIResolver(citypeUC), log)
		report, err := ciUC.QualityFindings(rootCtx, nil)
		if err != nil {
			fatal(log, "quality findings", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode quality findings report", err)
		}
		if failOnFindings && report.Total > 0 {
			fmt.Fprintf(os.Stderr, "quality findings: %d finding(s)\n", report.Total)
			os.Exit(1)
		}
		return
	}
	// Explicit access-audit retention cleanup (RFC-013 P1). Default window
	// comes from config or --audit-retention-days; dry-run counts without
	// deleting. A real cleanup writes one audit_cleanup row in the same
	// transaction as the delete.
	if cleanupAccessAudits {
		days := cfg.CMDBACL.AuditRetentionDays
		if auditRetentionDays > 0 {
			days = auditRetentionDays
		}
		if days <= 0 {
			days = cibiz.DefaultAccessAuditRetentionDays
		}
		cutoff := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour)
		ciRepo := cistore.NewRepo(db)
		ciUC := cibiz.NewUsecase(ciRepo, nil, log)
		report, err := ciUC.CleanupAccessAudits(rootCtx, cibiz.AccessAuditCleanupInput{
			Cutoff: cutoff, DryRun: dryRun,
		})
		if err != nil {
			fatal(log, "cleanup access audits", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode access audit cleanup report", err)
		}
		return
	}
	// Short-lived service instances whose observed_at stopped advancing are
	// moved to lifecycle_status=retired; no CI is hard-deleted. Dry-run reports
	// the batch without writes.
	if sweepShortLived {
		citypeUC := cmdbcitypebiz.NewUsecase(cmdbcitypedata.NewRepo(db), log)
		ciRepo := cistore.NewRepo(db)
		ciUC := cibiz.NewUsecase(ciRepo, cmdbcitypebiz.NewCIResolver(citypeUC), log)
		report, err := ciUC.SweepStaleServiceInstances(rootCtx, cibiz.ShortLivedSweepInput{
			Cutoff: time.Now().UTC().Add(-olderThan), DryRun: dryRun,
		})
		if err != nil {
			fatal(log, "sweep short-lived service instances", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode short-lived sweep report", err)
		}
		return
	}
	// The service-layer plan is read-only: it reports what the RFC-011 M1
	// classification can decide and what needs a human. Creating the target
	// CIs is a separate apply step after the review queue is empty.
	if planServiceLayers {
		report, err := cistore.PlanServiceLayers(rootCtx, db)
		if err != nil {
			fatal(log, "plan service layers", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode service layer plan", err)
		}
		return
	}
	// The apply is additive and resumable: it creates the target CIs for the
	// deterministic sources and records the source -> target mapping. Services
	// stay in the planner's review queue.
	if applyServiceLayers {
		citypeUC := cmdbcitypebiz.NewUsecase(cmdbcitypedata.NewRepo(db), log)
		ciRepo := cistore.NewRepo(db)
		ciUC := cibiz.NewUsecase(ciRepo, cmdbcitypebiz.NewCIResolver(citypeUC), log).
			WithLayerMappings(ciRepo)
		var decisions map[model.ID]string
		if serviceDecisionsPath != "" {
			decisions, err = readServiceDecisions(serviceDecisionsPath)
			if err != nil {
				fatal(log, "read service decisions", err)
			}
		}
		report, err := ciUC.ApplyServiceLayers(rootCtx, cibiz.ServiceLayerApplyInput{
			DryRun: dryRun, ClassifyService: classifyService, ServiceDecisions: decisions,
		})
		if err != nil {
			fatal(log, "apply service layers", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode service layer apply report", err)
		}
		return
	}
	// The M2 edge projection is additive toward the new layer: each mapped
	// legacy service -> application edge becomes a new business_service ->
	// application_service CONTAINS edge; the legacy edge is untouched.
	if applyServiceEdges {
		citypeUC := cmdbcitypebiz.NewUsecase(cmdbcitypedata.NewRepo(db), log)
		ciRepo := cistore.NewRepo(db)
		ciUC := cibiz.NewUsecase(ciRepo, cmdbcitypebiz.NewCIResolver(citypeUC), log).
			WithLayerMappings(ciRepo).
			WithServiceLayerEdges(ciRepo)
		report, err := ciUC.ApplyServiceEdges(rootCtx, cibiz.ServiceLayerEdgeApplyInput{DryRun: dryRun})
		if err != nil {
			fatal(log, "apply service layer edges", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode service layer edge report", err)
		}
		return
	}
	// The rollback is mapping-driven and refuses to delete a target whose live
	// graph has grown beyond the projected containment edges. A dry run reports
	// the scope; a refused run still prints the blocking relations.
	if rollbackServiceLayers {
		ciRepo := cistore.NewRepo(db)
		ciUC := cibiz.NewUsecase(ciRepo, nil, log).WithServiceLayerRollback(ciRepo)
		report, err := ciUC.RollbackServiceLayers(rootCtx, cibiz.ServiceLayerRollbackInput{DryRun: dryRun})
		if err != nil {
			fatal(log, "rollback service layers", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode service layer rollback report", err)
		}
		if len(report.Blocked) > 0 {
			fmt.Fprintf(os.Stderr,
				"rollback refused: %d live relation(s) are not inferred containment edges between batch targets\n",
				len(report.Blocked))
			os.Exit(1)
		}
		return
	}
	if planDeploymentGroups {
		report, err := cistore.PlanDeploymentGroups(rootCtx, db)
		if err != nil {
			fatal(log, "plan deployment groups", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode deployment group plan", err)
		}
		return
	}
	if applyDeploymentGroups {
		report, err := cistore.ApplyDeploymentGroups(rootCtx, db, dryRun)
		if err != nil {
			fatal(log, "apply deployment groups", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode deployment group apply report", err)
		}
		return
	}
	if planServiceGovernance {
		report, err := cistore.PlanServiceGovernance(rootCtx, db)
		if err != nil {
			fatal(log, "plan service governance", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode service governance plan", err)
		}
		return
	}
	if applyServiceGovernance {
		report, err := cistore.ApplyServiceGovernance(rootCtx, db, dryRun)
		if err != nil {
			fatal(log, "apply service governance", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode service governance report", err)
		}
		return
	}
	if planServiceResidual {
		report, err := cistore.PlanServiceResidualRelations(rootCtx, db)
		if err != nil {
			fatal(log, "plan service residual relations", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode service residual relation plan", err)
		}
		return
	}
	if applyServiceResidual {
		report, err := cistore.ApplyServiceResidualRelations(rootCtx, db, dryRun)
		if err != nil {
			fatal(log, "apply service residual relations", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode service residual relation report", err)
		}
		return
	}
	if planServiceCompletion {
		report, err := cistore.PlanServiceRelationCompletion(rootCtx, db)
		if err != nil {
			fatal(log, "plan service relation completion", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode service relation completion plan", err)
		}
		return
	}
	if applyServiceCompletion {
		report, err := cistore.ApplyServiceRelationCompletion(rootCtx, db, dryRun)
		if err != nil {
			fatal(log, "apply service relation completion", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode service relation completion report", err)
		}
		return
	}
	if planLegacyModelRetirement {
		report, err := cmdbcitypedata.PlanLegacyModelRetirement(rootCtx, db, cistore.VerifyLegacyModelMigrationComplete)
		if err != nil {
			fatal(log, "plan legacy model retirement", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode legacy model retirement plan", err)
		}
		return
	}
	if applyLegacyModelRetirement {
		report, err := cmdbcitypedata.ApplyLegacyModelRetirement(rootCtx, db, dryRun, cistore.VerifyLegacyModelMigrationComplete)
		if err != nil {
			fatal(log, "apply legacy model retirement", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode legacy model retirement report", err)
		}
		return
	}
	if planLegacyRelationCompletion {
		report, err := cistore.PlanLegacyRelationCompletion(rootCtx, db)
		if err != nil {
			fatal(log, "plan legacy relation completion", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode legacy relation completion plan", err)
		}
		return
	}
	if applyLegacyRelationCompletion {
		report, err := cistore.ApplyLegacyRelationCompletion(rootCtx, db, dryRun)
		if err != nil {
			fatal(log, "apply legacy relation completion", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode legacy relation completion report", err)
		}
		return
	}
	// The APM/collector CALLS ingestion: explicit CI pairs with provenance,
	// observation time and call attributes. The producer resolves its own
	// service names; the CMDB does not guess.
	if ingestCallEdgesPath != "" {
		edges, err := readCallEdges(ingestCallEdgesPath)
		if err != nil {
			fatal(log, "read call edges", err)
		}
		citypeUC := cmdbcitypebiz.NewUsecase(cmdbcitypedata.NewRepo(db), log)
		ciRepo := cistore.NewRepo(db)
		ciUC := cibiz.NewUsecase(ciRepo, cmdbcitypebiz.NewCIResolver(citypeUC), log)
		report, err := ciUC.IngestCallEdges(rootCtx, cibiz.CallEdgeIngestInput{
			DryRun: dryRun, DefaultEvidenceSource: "collector:apm", Edges: edges,
		})
		if err != nil {
			fatal(log, "ingest call edges", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode call edge report", err)
		}
		return
	}
	// The example importer loads the reviewed synthetic scenarios through the
	// ordinary write use cases. It is explicit, tenant-scoped and idempotent;
	// dry-run rolls every case back and a real run commits one use-case write at
	// a time so a failure can be resumed by rerunning.
	if importExamplesPath != "" {
		ctx, cancel := context.WithTimeout(rootCtx, 30*time.Minute)
		defer cancel()
		report, err := runImportExamples(ctx, db, log, importExamplesPath, dryRun)
		if report != nil {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			if encodeErr := enc.Encode(report); encodeErr != nil && err == nil {
				err = fmt.Errorf("encode example import report: %w", encodeErr)
			}
		}
		if err != nil {
			fatal(log, "import examples", err)
		}
		return
	}
	// The managed vocabulary is provisioned EXPLICITLY. Some target words have
	// no legacy rule to split and are not needed by the built-in bootstrap, so
	// without this command a new writer would have no semantically configured
	// type to use. Existing rows are never overwritten.
	if ensureVocabulary {
		report, err := cistore.EnsureRelationVocabulary(rootCtx, db, dryRun)
		if err != nil {
			fatal(log, "ensure relation vocabulary", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode vocabulary report", err)
		}
		return
	}
	if ensureAIOpsModels {
		ctx, cancel := context.WithTimeout(rootCtx, 2*time.Minute)
		defer cancel()
		repo := cmdbcitypedata.NewRepo(db)
		install := repo.EnsureAIOpsModels
		if cacheCatalogue {
			install = func(ctx context.Context) (*cmdbcitypebiz.AIOpsChanges, error) {
				return repo.EnsureCacheModels(ctx, repairAccountRule)
			}
		} else if resilience {
			install = func(ctx context.Context) (*cmdbcitypebiz.AIOpsChanges, error) {
				return repo.EnsureResilienceModels(ctx, repairAccountRule)
			}
		}
		report, err := install(ctx)
		if err != nil {
			fatal(log, "install AIOps catalogue", err)
		}
		if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
			fatal(log, "encode AIOps catalogue report", err)
		}
		return
	}
	// The built-in model bootstrap is the same explicit admin action the HTTP
	// endpoint exposes, available to an operator without a session. It creates
	// the DCIM/IPAM models and the RFC-011 service-layer template, and leaves
	// every existing model untouched.
	if ensureBuiltinModels {
		citypeUC := cmdbcitypebiz.NewUsecase(cmdbcitypedata.NewRepo(db), log)
		got, err := citypeUC.EnsureBuiltinModels(rootCtx, cmdbcitypebiz.BuiltinEnsureInput{
			Models:    cibiz.AllBuiltinModels(),
			Relations: cibiz.AllBuiltinRelations(),
		})
		if err != nil {
			fatal(log, "ensure builtin models", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(got); err != nil {
			fatal(log, "encode builtin model report", err)
		}
		return
	}

	if cleanupLegacyK8sRelations {
		report, err := cmdbcitypedata.CleanupLegacyK8sClusterRelations(rootCtx, db, dryRun)
		if err != nil {
			fatal(log, "cleanup legacy k8s relations", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode legacy k8s relation cleanup report", err)
		}
		return
	}

	// Explicit additive repair for built-in static choice values. It preserves
	// existing operator values (cluster_type is shared with legacy DB cluster
	// models) and only appends missing contract values.
	if ensureBuiltinChoices {
		citypeUC := cmdbcitypebiz.NewUsecase(cmdbcitypedata.NewRepo(db), log)
		report, err := citypeUC.EnsureBuiltinChoices(rootCtx, cibiz.AllBuiltinModels(), dryRun)
		if err != nil {
			fatal(log, "ensure builtin choices", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode builtin choices report", err)
		}
		return
	}

	// Schema compatibility is a read-only CI gate: it compares the built-in
	// model/relation/vocabulary contract with the live database and exits
	// non-zero on an error-level mismatch. Warnings are reported for operator
	// drift that the bootstrap deliberately never overwrites.
	if checkSchemaCompatibility {
		citypeUC := cmdbcitypebiz.NewUsecase(cmdbcitypedata.NewRepo(db), log)
		report, err := citypeUC.CheckBuiltinCompatibility(rootCtx, cibiz.AllBuiltinModels(), cibiz.AllBuiltinRelations())
		if err != nil {
			fatal(log, "check schema compatibility", err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fatal(log, "encode schema compatibility report", err)
		}
		if !report.Compatible {
			fmt.Fprintf(os.Stderr, "schema compatibility: %d error(s), %d warning(s)\n", report.Errors, report.Warnings)
			os.Exit(1)
		}
		return
	}

	// A malformed dedicated signing seed must stop the process: continuing
	// without a trust anchor would silently downgrade task verification.
	if _, _, err := cmdbdiscoverybiz.SigningKeyFromEnv(); err != nil {
		fatal(log, "discovery task signing key", err)
	}

	s3UseSSL := cfg.FileStorage.S3UseSSL
	handlers, closeTriggers, qualityUC := buildHandlers(db, log, cmdbfilebiz.Options{
		DefaultLocalPath:        cfg.FileStorage.LocalDir,
		DefaultStorageBackend:   cfg.FileStorage.Backend,
		DefaultS3EndpointURL:    cfg.FileStorage.S3EndpointURL,
		DefaultS3AccessKey:      cfg.FileStorage.S3AccessKey,
		DefaultS3SecretKey:      cfg.FileStorage.S3SecretKey,
		DefaultS3BucketName:     cfg.FileStorage.S3BucketName,
		DefaultS3Region:         cfg.FileStorage.S3Region,
		DefaultS3UseSSL:         &s3UseSSL,
		DefaultPreviewURL:       cfg.FileStorage.PreviewURL,
		DefaultFileFetchBaseURL: cfg.FileStorage.FileFetchBaseURL,
		PreviewInternalURL:      cfg.FileStorage.PreviewInternalURL,
		DefaultMaxFileSizeMB:    cfg.FileStorage.MaxFileSizeMB,
		SignerSecret:            cfg.JWT.Secret,
	})
	qualityUC.WithACLMode(cibiz.NormalizeACLMode(cfg.CMDBACL.Mode))
	log.Info("cmdb access control mode", slog.String("acl_mode", string(qualityUC.ACLMode())))
	signer := auth.NewSigner(cfg.JWT.Secret, cfg.JWT.AccessTTL, cfg.JWT.RefreshTTL)
	apiMux := newRouter(db, signer, handlers, version, log)

	apiServer := httpserver.New(cfg.HTTPAddr, apiMux, log.With(slog.String("listener", "api")))
	metricsRegistry := prom.NewRegistry()
	qualityUC.WithACLMetrics(metricsRegistry)
	qualityLog := log.With(slog.String("comp", "cmdb-quality-monitor"))
	qualityMonitor := cibiz.NewQualityMonitor(qualityUC, metricsRegistry, cibiz.QualityMonitorConfig{
		Interval:         cfg.CMDBQuality.MonitorInterval,
		SnapshotInterval: cfg.CMDBQuality.SnapshotInterval,
	}, qualityLog)
	if qualityMonitor != nil {
		qualityLog.Info("cmdb quality monitor enabled",
			slog.Duration("interval", qualityMonitor.Interval()),
			slog.Duration("snapshot_interval", cfg.CMDBQuality.SnapshotInterval))
	} else {
		qualityLog.Info("cmdb quality monitor disabled")
	}
	metricsMux := chi.NewRouter()
	metricsMux.Handle("/metrics", prom.Handler(metricsRegistry))
	metricsServer := httpserver.New(cfg.MetricsAddr, metricsMux, log.With(slog.String("listener", "metrics")))

	eg, egCtx := errgroup.WithContext(rootCtx)
	eg.Go(func() error { return apiServer.Start(egCtx) })
	eg.Go(func() error { return metricsServer.Start(egCtx) })
	if qualityMonitor != nil {
		eg.Go(func() error { return qualityMonitor.Run(egCtx) })
	}
	if err := eg.Wait(); err != nil && !errors.Is(err, context.Canceled) {
		fatal(log, "service stopped with error", err)
	}

	// The HTTP servers have stopped, so no more writes can enqueue firings.
	// Draining here gives the queued ones their deadline instead of dropping
	// them at process exit.
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := closeTriggers(shutdownCtx); err != nil {
		log.Warn("trigger dispatcher did not drain", slog.Any("err", err))
	}
	log.Info("shutdown complete", slog.String("version", version))
}

func printUsage() {
	fmt.Fprintln(os.Stdout, `usage: nexus-hilbert-cmdb [option]

Operational commands (choose one):
  --check-schema-compatibility   compare built-in schema/vocabulary contract (read-only)
  --quality-report               print data-quality snapshot (read-only)
  --quality-findings             print threshold-evaluated quality findings (read-only)
  --plan-host-mapping            print legacy host mapping plan (read-only)
  --plan-cache-migration         print Redis database/db_cluster cache migration plan (read-only)
  --apply-cache-migration        create cache CIs/mappings/relations from Redis database records (use --dry-run to preview)
  --promote-cache-standalone     convert mapped standalone cache CIs into cache_mw_cluster + cache_mw_instance (use --dry-run to preview)
  --delete-cache-legacy          delete migrated Redis database/db_cluster source CIs and their legacy relations (use --dry-run to preview)
  --apply-host-mapping           materialize legacy host/platform mapping (use --dry-run to preview)
  --host-kind-overrides <list>   explicit host review decisions: ci_id=physical_server|virtual_machine|cloud_instance,...
  --platform-type-overrides <list> explicit platform review decisions: ci_id=bare_metal|virtualization|hci|private_cloud|public_cloud|other,...
  --migrate-host-attribute-types move host byte attributes from TEXT to FLOAT (use --dry-run to preview)
  --plan-relation-split          print relation split plan (read-only)
  --plan-service-layers          print service layer plan (read-only)
  --plan-deployment-groups       print legacy app_cluster -> deployment_group plan (read-only)
  --plan-service-governance      print legacy product/sla -> business_service governance plan (read-only)
  --plan-service-residual-relations print remaining members MANAGES / service CONNECTS_TO plan (read-only)
  --plan-service-relation-completion print remaining DEPENDS_ON / governance plan (read-only)
  --plan-legacy-relation-completion print remaining deployed/member/db/container edge plan (read-only)
  --plan-legacy-model-retirement print legacy source model retirement plan (read-only)
  --plan-choice-repair           print choice repair plan (read-only)
  --sweep-short-lived            retire stale service instances (use --dry-run to preview)
  --cleanup-access-audits        delete access audit rows older than retention (use --dry-run to preview)
  --cleanup-relations            remove semantic-noise relations (use --dry-run to preview)
  --split-relations              apply relation split (use --dry-run to preview)
  --ensure-relation-vocabulary   provision managed relation vocabulary
  --ensure-aiops-models          extend an existing CMDB with the reviewed AIOps catalogue
  --with-resilience              include MQ and disaster recovery with --ensure-aiops-models
  --with-cache                   apply the cache overlay with --ensure-aiops-models (baseline catalogue already installed)
  --repair-account-rule-145      additionally verify and correct the known account rule in place
  --ensure-builtin-models        create built-in AIOps models/relations
  --cleanup-legacy-k8s-relations remove old K8s node/workload -> cluster rules (use --dry-run to preview)
  --ensure-builtin-choices       add missing built-in choice values (use --dry-run to preview)
  --backfill-model-aliases       fill missing standard alias fields on new AIOps models (use --dry-run to preview)
  --backfill-model-uuids         fill missing standard uuid IDs on new AIOps models (use --dry-run to preview)
  --normalize-model-identity     set every active model to uuid identity and name display (use --dry-run to preview)
  --apply-service-layers         apply service layer plan
  --apply-service-edges          apply service layer edges
  --rollback-service-layers      roll back service layer apply
  --apply-deployment-groups      materialize legacy app_cluster -> deployment_group mapping (use --dry-run to preview)
  --apply-service-governance     project legacy product/sla governance edges to business_service (use --dry-run to preview)
  --apply-service-residual-relations project remaining members MANAGES / service CONNECTS_TO edges (use --dry-run to preview)
  --apply-service-relation-completion project remaining DEPENDS_ON / governance edges (use --dry-run to preview)
  --apply-legacy-relation-completion project remaining deployed/member/db/container edges (use --dry-run to preview)
  --apply-legacy-model-retirement disable/delete migration-source models after verification (use --dry-run to preview)
  --apply-choice-repair          apply choice label repair
  --ingest-call-edges <file>     ingest CALLS edges JSON
  --import-examples <file>       import synthetic example scenarios (use --dry-run to preview)

Options:
  --skip-migrations              do not run startup migrations; valid only with read-only commands
  --dry-run                      preview supported commands without mutations
  --fail-on-findings             exit 1 when --quality-findings reports findings
  --older-than <duration>        short-lived TTL for --sweep-short-lived (default 24h)
  --audit-retention-days <days>  retention days for --cleanup-access-audits (default from config/180)
  --tenant-id <id>               RFC-013 tenant scope for CLI maintenance commands (default "default")
  --service-decisions <file>     owner decisions CSV for --apply-service-layers (use - for stdin)
  --healthcheck                  check the local HTTP health endpoint
  --version, -v                  print version
  -h, --help                     show this help`)
}

// readCallEdges reads the collector's CALLS edges: a JSON array of the fields
// CallEdgeInput documents. The producer resolves service names to CI ids.
func readCallEdges(path string) ([]cibiz.CallEdgeInput, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var edges []cibiz.CallEdgeInput
	if err := json.Unmarshal(raw, &edges); err != nil {
		return nil, err
	}
	return edges, nil
}

// readServiceDecisions reads the owner's review decisions for the RFC-011
// service queue: a CSV with `ci_id,target_model`, optionally preceded by a
// header. The accepted targets are business_service, application_service and
// the service_catalog for ledger/IT support entries.
func readServiceDecisions(path string) (map[model.ID]string, error) {
	var input io.Reader
	if path == "-" {
		input = os.Stdin
	} else {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		input = f
	}
	reader := csv.NewReader(input)
	reader.FieldsPerRecord = 2
	rows, err := reader.ReadAll()
	if err != nil {
		return nil, err
	}
	out := make(map[model.ID]string, len(rows))
	for i, row := range rows {
		idText := strings.TrimSpace(row[0])
		target := strings.TrimSpace(row[1])
		if i == 0 && strings.EqualFold(idText, "ci_id") {
			continue
		}
		id, parseErr := strconv.ParseUint(idText, 10, 64)
		if parseErr != nil || id == 0 {
			return nil, fmt.Errorf("row %d: ci_id %q", i+1, idText)
		}
		if target != "business_service" && target != "application_service" && target != "service_catalog" {
			return nil, fmt.Errorf("row %d: target_model %q", i+1, target)
		}
		if _, dup := out[model.ID(id)]; dup {
			return nil, fmt.Errorf("row %d: duplicate ci_id %d", i+1, id)
		}
		out[model.ID(id)] = target
	}
	return out, nil
}

func fatal(log *slog.Logger, msg string, err error) {
	log.Error(msg, slog.Any("err", err))
	os.Exit(1)
}

func parseHostMappingOverrides(raw, label string, valid func(string) bool) (map[model.ID]string, error) {
	out := map[model.ID]string{}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return out, nil
	}
	for _, pair := range strings.Split(raw, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		parts := strings.SplitN(pair, "=", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("--%s overrides must use ci_id=value pairs", strings.ReplaceAll(label, "_", "-"))
		}
		id, err := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("--%s override has invalid CI id %q", strings.ReplaceAll(label, "_", "-"), parts[0])
		}
		value := strings.TrimSpace(parts[1])
		if !valid(value) {
			return nil, fmt.Errorf("--%s override has invalid value %q", strings.ReplaceAll(label, "_", "-"), value)
		}
		out[model.ID(id)] = value
	}
	return out, nil
}

func validHostKindOverride(kind string) bool {
	switch kind {
	case "physical_server", "virtual_machine", "cloud_instance":
		return true
	default:
		return false
	}
}

func validPlatformTypeOverride(platformType string) bool {
	switch platformType {
	case "bare_metal", "virtualization", "hci", "private_cloud", "public_cloud", "other":
		return true
	default:
		return false
	}
}

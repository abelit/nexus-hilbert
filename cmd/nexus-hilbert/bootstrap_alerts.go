package main

import (
	"context"
	"log/slog"
	"strings"
	"time"

	cmdbclient "github.com/abelit/nexus-hilbert/internal/manager/biz/aiops/tools/cmdb"
	managerbizalert "github.com/abelit/nexus-hilbert/internal/manager/biz/alert"
	managercases "github.com/abelit/nexus-hilbert/internal/manager/biz/alert/cases"
	managerbizingest "github.com/abelit/nexus-hilbert/internal/manager/biz/alert/ingest"
	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/resourcematch"
	devicebiz "github.com/abelit/nexus-hilbert/internal/manager/biz/device"
	managerbizmetric "github.com/abelit/nexus-hilbert/internal/manager/biz/metric"
	topologybiz "github.com/abelit/nexus-hilbert/internal/manager/biz/topology"
	manageralertdata "github.com/abelit/nexus-hilbert/internal/manager/data/alert/store"
	managermetricdata "github.com/abelit/nexus-hilbert/internal/manager/data/metric/store"
	modelalert "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	managersvcalert "github.com/abelit/nexus-hilbert/internal/manager/service/alert"
	managersvcmetric "github.com/abelit/nexus-hilbert/internal/manager/service/metric"
	"github.com/abelit/nexus-hilbert/internal/pkg/config"
)

type alertsModule struct {
	alertRepo             *manageralertdata.Repo
	alertUC               *managerbizalert.Usecase
	alertRules            *managerbizalert.CachedRulesProvider
	alertResolver         *managerbizalert.DBChannelResolver
	alertInhibitor        *managerbizalert.BuiltinInhibitor
	metricIngestSvc       *managerbizalert.NoopHostMetricIngester
	ingestSvc             managersvcalert.IngestWebhookService
	ingestControl         managersvcalert.IngestControlService
	ingestPromotion       managersvcalert.IngestPromotionService
	ingestWorker          *managerbizingest.TaskWorker
	nativeEpisodeScanner  *managerbizingest.NativeScanner
	resourceScanner       *resourcematch.Scanner
	caseBuilder           *managercases.Builder
	caseRecoveryVerifier  *managercases.RecoveryVerifier
	caseRecoveryCollector *managercases.RecoveryCollector
	caseUC                *managercases.Usecase
	caseAIRecovery        *managercases.RecoveryWorker
	caseAIScheduler       *managercases.AutoScheduler
}

func bootstrapAlerts(rootCtx context.Context, cfg *config.Config, log *slog.Logger, storage *storageModule, cmdbClient *cmdbclient.Client, deviceUC *devicebiz.Usecase, topologyUC *topologybiz.Usecase) *alertsModule {
	// PR-F: MySQL fast path commented out — single source of truth is now
	// cloud Prometheus. Edges still emit push_host_metrics for backward
	// compat (NoopHostMetricIngester drops the batch); host-metric alerts
	// are evaluated by the Prom-backed PipelineEvaluator on its 30s ticker.
	// No MySQL writes happen and no /v1/edges/{id}/metrics MySQL handler
	// is registered. The Prom-backed handler below replaces it.
	//
	// metricWriter := managermetricdata.NewBizWriter(db)
	// metricReader := managermetricdata.NewBizReader(db)
	// metricIngester := managerbizmetric.NewIngester(metricWriter, reg, log)
	_ = managermetricdata.NewBizReader // keep imports alive while file is in tree
	_ = managerbizmetric.NewIngester

	// Alert subdomain — incident lifecycle, silence consumption, delivery
	// persistence. The host metric decorator below feeds the
	// firing path; the pipeline evaluator (started below) layers in
	// pipeline-health rules on the same usecase.
	alertRepo := manageralertdata.NewRepo(storage.db)
	alertUC := managerbizalert.NewUsecase(alertRepo, log.With(slog.String("comp", "alert")))
	if err := manageralertdata.SeedChannelsFromConfig(rootCtx, alertRepo, cfg.Notification); err != nil {
		log.Warn("seed notification channels", slog.Any("err", err))
	}
	if err := manageralertdata.SeedBuiltinRules(rootCtx, alertRepo, cfg.Alert); err != nil {
		log.Warn("seed builtin alert rules", slog.Any("err", err))
	}
	alertRules := managerbizalert.NewCachedRulesProvider(
		alertRepo,
		cfg.Alert.EvaluatorInterval,
		log.With(slog.String("comp", "alert-rules")),
	)
	if err := alertRules.Refresh(rootCtx); err != nil {
		log.Warn("alert rules initial refresh", slog.Any("err", err))
	}
	alertUC.SetRuleCacheRefresher(alertRules)
	alertResolver := managerbizalert.NewDBChannelResolver(alertRepo, cfg.Notification.DefaultChannels)
	// Honour rule-level notify_channel_ids overrides — resolver looks
	// the rule up by key and reads its NotifyChannelIDsJSON.
	alertResolver.SetRuleLookup(alertRepo.GetRuleByKey)
	alertInhibitor := managerbizalert.NewBuiltinInhibitor(alertRepo)
	// Lifecycle alerting path was removed in — every
	// "edge offline" alert is now a metric_raw rule on the
	// edge_last_seen_seconds_ago gauge that PipelineEvaluator refreshes
	// every tick. Detection delay = 1× evaluator interval (default 30s).

	//-final collapse: HostMetricDecorator is gone. Every
	// host-metric threshold alert is a metric_raw rule the
	// PipelineEvaluator runs against Prom on its 30s ticker. The
	// push_host_metrics tunnel handler is still wired (legacy edge
	// agents) but we no longer evaluate alerts inline; the no-op
	// ingester just accepts the batch so edges back off cleanly.
	// New edges write directly to Prom via push_prom_samples.
	metricIngestSvc := managerbizalert.NewNoopHostMetricIngester()

	// Alertmanager ingest: server-bound source policy and isolated tables.
	// Shadow is the default. Active formal mirror writes additionally require
	// the explicit ActiveWritesEnabled gate; otherwise the route stays 404.
	ingestBinding := buildAlertIngestBinding(cfg.AlertIngest, log)
	ingestRepo := manageralertdata.NewIngestRepo(storage.db)
	var nativeEpisodeScanner *managerbizingest.NativeScanner
	if cfg.Alert.NativeEpisodesEnabled {
		nativeEpisodeScanner = managerbizingest.NewNativeScanner(ingestRepo, managerbizingest.NativeScannerOptions{
			Log: log.With(slog.String("comp", "alert-native-episodes")),
		})
	}
	var resourceScanner *resourcematch.Scanner
	if cfg.Alert.ResourceResolveEnabled {
		var resolver resourcematch.Resolver
		if cmdbClient != nil && cfg.CMDB.ServiceReadEnabled {
			resolver = cmdbResourceResolver{client: cmdbClient}
		}
		var fingerprint resourcematch.DeviceFingerprint
		if deviceUC != nil {
			fingerprint = func(ctx context.Context, deviceID uint64) (string, error) {
				d, err := deviceUC.Get(ctx, deviceID)
				if err != nil {
					return "", err
				}
				return d.Fingerprint, nil
			}
		}
		resourceScanner = resourcematch.NewScanner(ingestRepo, resolver, fingerprint, resourcematch.ScannerOptions{
			Log: log.With(slog.String("comp", "alert-resource-match")),
		})
	}
	caseRepo := manageralertdata.NewCaseRepo(storage.db)
	caseUC := managercases.NewUsecase(caseRepo)
	if topologyUC != nil && cmdbClient != nil {
		caseUC.SetPropagationProvider(
			topologyPropagationReader{topology: topologyUC},
			topologyNodeCIResolver{client: cmdbClient},
		)
	}
	if cmdbClient != nil {
		caseUC.SetCMDBPropagationProvider(cmdbPropagationProvider{client: cmdbClient})
		caseUC.SetReportTargetAccessChecker(cmdbReportTargetChecker{client: cmdbClient})
	}
	var caseAIRecovery *managercases.RecoveryWorker
	var caseAIScheduler *managercases.AutoScheduler
	hasCaseStrategy := cfg.Alert.InvestigationStrategyForFamily("") == "case"
	for _, fam := range cfg.Alert.CaseInvestigationFamilyStrategies {
		if strings.EqualFold(strings.TrimSpace(fam), "case") {
			hasCaseStrategy = true
			break
		}
	}
	if cfg.Alert.CaseAIEnabled {
		caseAIRecovery = managercases.NewRecoveryWorker(caseUC, 30*time.Second, 20, log.With(slog.String("comp", "alert-case-ai-recovery")))
		if hasCaseStrategy {
			caseUC.SetAutoInvestigationEnabled(true)
			caseUC.SetAutoInvestigationStrategyResolver(func(c *modelalert.Case) string {
				if c == nil {
					return cfg.Alert.InvestigationStrategyForFamily("")
				}
				if strings.TrimSpace(c.InvestigationStrategy) != "" {
					return c.InvestigationStrategy
				}
				return cfg.Alert.InvestigationStrategyForFamily(c.FaultFamily)
			})
			caseAIScheduler = managercases.NewAutoScheduler(caseUC, 30*time.Second, 20, log.With(slog.String("comp", "alert-case-ai-scheduler")))
		}
	}
	var caseBuilder *managercases.Builder
	var caseRecoveryVerifier *managercases.RecoveryVerifier
	var caseRecoveryCollector *managercases.RecoveryCollector
	if cfg.Alert.CasesEnabled {
		caseBuilder = managercases.NewBuilder(caseRepo, managercases.BuilderOptions{
			Log:              log.With(slog.String("comp", "alert-cases")),
			StrategyResolver: cfg.Alert.InvestigationStrategyForFamily,
		})
		caseRecoveryVerifier = managercases.NewRecoveryVerifier(caseUC, 30*time.Second, 50, log.With(slog.String("comp", "alert-case-recovery")))
		caseRecoveryCollector = managercases.NewRecoveryCollector(caseUC, 30*time.Second, 50, log.With(slog.String("comp", "alert-case-recovery-collector")))
	}
	ingestUC := managerbizingest.NewUsecase(ingestRepo, ingestBinding, log.With(slog.String("comp", "alert-ingest")))
	ingestSvc := managersvcalert.NewIngestWebhookService(ingestUC, managersvcalert.IngestWebhookOptions{
		Timeout:       cfg.AlertIngest.RequestTimeout,
		MaxInflight:   cfg.AlertIngest.MaxInflight,
		RatePerSecond: cfg.AlertIngest.RatePerSecond,
		RateBurst:     cfg.AlertIngest.RateBurst,
	})
	ingestControl := managersvcalert.NewIngestControlService(ingestUC)
	ingestPromotion := managersvcalert.NewIngestPromotionService(ingestRepo)
	var ingestWorker *managerbizingest.TaskWorker
	if ingestSvc.Enabled() {
		wake := make(chan struct{}, 1)
		ingestUC.SetWaker(func(scope string) {
			if scope != ingestBinding.Scope() {
				return
			}
			select {
			case wake <- struct{}{}:
			default:
			}
		})
		ingestWorker = managerbizingest.NewTaskWorker(ingestUC, managerbizingest.TaskWorkerOptions{
			Wake: wake,
			Log:  log.With(slog.String("comp", "alert-ingest-worker")),
		})
	}
	if cfg.AlertIngest.Token != "" && cfg.AlertIngest.Mode != "shadow" && !ingestBinding.ActiveWritesEnabled {
		log.Warn("alertmanager webhook disabled: active mode requires the explicit active-writes gate",
			slog.String("mode", cfg.AlertIngest.Mode))
	}
	// PR-F: legacy MySQL-backed metric service + handler removed from the
	// router. Replacement registered after promQueryClient is constructed.
	// metricQuery := managerbizmetric.NewQueryUsecase(metricReader, log)
	// metricSvc := managersvcmetric.New(metricIngester, metricQuery, log)
	// metricHandler := managerservermetric.NewHandler(metricSvc)
	_ = managersvcmetric.New

	return &alertsModule{
		alertRepo:             alertRepo,
		alertUC:               alertUC,
		alertRules:            alertRules,
		alertResolver:         alertResolver,
		alertInhibitor:        alertInhibitor,
		metricIngestSvc:       metricIngestSvc,
		ingestSvc:             ingestSvc,
		ingestControl:         ingestControl,
		ingestPromotion:       ingestPromotion,
		ingestWorker:          ingestWorker,
		nativeEpisodeScanner:  nativeEpisodeScanner,
		resourceScanner:       resourceScanner,
		caseBuilder:           caseBuilder,
		caseRecoveryVerifier:  caseRecoveryVerifier,
		caseRecoveryCollector: caseRecoveryCollector,
		caseUC:                caseUC,
		caseAIRecovery:        caseAIRecovery,
		caseAIScheduler:       caseAIScheduler,
	}
}

func buildAlertIngestBinding(cfg config.AlertIngestConfig, log *slog.Logger) managerbizingest.SourceBinding {
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode == "" {
		mode = "shadow"
	}
	policyVersion := "m1-shadow-v1"
	if mode == "active" && cfg.ActiveWritesEnabled {
		policyVersion = "m2-active-v1"
	}
	b := managerbizingest.SourceBinding{
		DomainID:            strings.TrimSpace(cfg.DomainID),
		OriginID:            strings.TrimSpace(cfg.OriginID),
		Mode:                mode,
		ActiveWritesEnabled: cfg.ActiveWritesEnabled,
		ClusterUID:          strings.TrimSpace(cfg.ClusterUID),
		ClusterLabel:        strings.TrimSpace(cfg.ClusterLabel),
		PolicyVersion:       policyVersion,
		MappingVersion:      managerbizingest.MappingVersionAMv1,
		ExpectedControls:    cfg.ExpectedControls,
		WatchdogRepeat:      cfg.WatchdogRepeat,
		WatchdogGrace:       cfg.WatchdogGrace,
	}
	currentToken := strings.TrimSpace(cfg.Token)
	if currentToken != "" {
		b.CurrentTokenConfigured = true
		b.TokenDigests = append(b.TokenDigests, managerbizingest.TokenDigest(currentToken))
	}
	seenTokens := map[[32]byte]struct{}{}
	if currentToken != "" {
		seenTokens[managerbizingest.TokenDigest(currentToken)] = struct{}{}
	}
	for _, token := range cfg.PreviousTokens {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		d := managerbizingest.TokenDigest(token)
		if _, dup := seenTokens[d]; dup {
			continue
		}
		seenTokens[d] = struct{}{}
		b.TokenDigests = append(b.TokenDigests, d)
	}
	if currentToken == "" && len(b.TokenDigests) > 0 {
		log.Warn("alertmanager webhook disabled: previous token is configured without a current token")
	}
	if strings.TrimSpace(cfg.ClusterMap) != "" {
		b.ClusterMap = map[string]string{}
		for _, pair := range strings.Split(cfg.ClusterMap, ",") {
			parts := strings.SplitN(strings.TrimSpace(pair), "=", 2)
			if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
				log.Warn("ignoring malformed alertmanager webhook cluster map entry", slog.String("entry", pair))
				continue
			}
			b.ClusterMap[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
		}
	}
	if len(cfg.AllowedEnvironments) > 0 {
		b.AllowedEnvironments = make(map[string]struct{}, len(cfg.AllowedEnvironments))
		for _, env := range cfg.AllowedEnvironments {
			if env = strings.ToLower(strings.TrimSpace(env)); env != "" {
				b.AllowedEnvironments[env] = struct{}{}
			}
		}
	}
	return b
}

package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"

	"gorm.io/gorm"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	cmdbcitypebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/citype"
	cistore "github.com/abelit/nexus-hilbert/internal/cmdb/data/ci/store"
	cmdbcitypedata "github.com/abelit/nexus-hilbert/internal/cmdb/data/citype/store"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
)

var errExampleDryRunRollback = errors.New("cmdb examples: dry run rollback")

const exampleImportWorkers = 8

// cachingResolver keeps the model metadata stable across the many instance
// writes of one import run. The definitions do not change during the run, and
// repeating the same type/attribute queries per instance dominates the cost
// over a high-latency port-forward.
type cachingResolver struct {
	base cibiz.TypeResolver
	mu   sync.RWMutex
	sets map[string]*cibiz.AttributeSet
	rels map[[2]model.ID]cachedRelation
}

type cachedRelation struct {
	rule cibiz.TypeRelationRule
	ok   bool
}

func newCachingResolver(base cibiz.TypeResolver) *cachingResolver {
	return &cachingResolver{base: base, sets: map[string]*cibiz.AttributeSet{}, rels: map[[2]model.ID]cachedRelation{}}
}

func (c *cachingResolver) ResolveForCI(ctx context.Context, ref string) (*cibiz.AttributeSet, error) {
	c.mu.RLock()
	set, ok := c.sets[ref]
	c.mu.RUnlock()
	if ok {
		return set, nil
	}
	set, err := c.base.ResolveForCI(ctx, ref)
	if err != nil {
		return nil, err
	}
	if set != nil {
		c.mu.Lock()
		c.sets[ref] = set
		c.mu.Unlock()
	}
	return set, nil
}

func (c *cachingResolver) RelationBetween(ctx context.Context, parent, child model.ID) (cibiz.TypeRelationRule, bool, error) {
	key := [2]model.ID{parent, child}
	c.mu.RLock()
	entry, ok := c.rels[key]
	c.mu.RUnlock()
	if ok {
		return entry.rule, entry.ok, nil
	}
	rule, found, err := c.base.RelationBetween(ctx, parent, child)
	if err != nil {
		return cibiz.TypeRelationRule{}, false, err
	}
	c.mu.Lock()
	c.rels[key] = cachedRelation{rule: rule, ok: found}
	c.mu.Unlock()
	return rule, found, nil
}

func (c *cachingResolver) HierarchyLevels(ctx context.Context, root model.ID, maxLevel int, reverse bool) (cibiz.HierarchyLevels, error) {
	return c.base.HierarchyLevels(ctx, root, maxLevel, reverse)
}

func newExampleUsecase(db *gorm.DB, log *slog.Logger, resolver cibiz.TypeResolver) *cibiz.Usecase {
	return cibiz.NewUsecase(cistore.NewRepo(db), resolver, log).
		WithProjectionRepo(cistore.NewProjectionRepo(db))
}

// runImportExamples loads the synthetic example scenarios from a fixture file.
//
// Dry-run runs every case in a transaction that is always rolled back, so the
// full write path (validation, ownership, cardinality, relation semantics) is
// exercised without persisting anything. A real import runs cases through a
// small worker pool; each use-case write keeps its own short transaction and
// the whole run is idempotent, so a failure can be resumed by rerunning.
func runImportExamples(ctx context.Context, db *gorm.DB, log *slog.Logger, path string, dryRun bool) (*cibiz.ExampleImportReport, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open fixture: %w", err)
	}
	defer f.Close()
	fixture, err := cibiz.ParseExampleFixture(f)
	if err != nil {
		return nil, err
	}
	report := &cibiz.ExampleImportReport{DryRun: dryRun}
	caseIDs := fixture.CaseIDs()
	citypeUC := cmdbcitypebiz.NewUsecase(cmdbcitypedata.NewRepo(db), log)
	resolver := newCachingResolver(cmdbcitypebiz.NewCIResolver(citypeUC))
	if dryRun {
		for _, caseID := range caseIDs {
			var result *cibiz.ExampleCaseResult
			txErr := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				got, err := newExampleUsecase(tx, log, resolver).ImportExampleCase(ctx, fixture, caseID, cibiz.ExampleImportOptions{})
				if err != nil {
					return err
				}
				result = got
				return errExampleDryRunRollback
			})
			if txErr != nil && !errors.Is(txErr, errExampleDryRunRollback) {
				return report, fmt.Errorf("case %s: %w", caseID, txErr)
			}
			report.Add(result)
		}
		return report, nil
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := make(chan int)
	results := make([]*cibiz.ExampleCaseResult, len(caseIDs))
	errs := make([]error, len(caseIDs))
	var wg sync.WaitGroup
	var rootErr error
	var errMu sync.Mutex
	for range exampleImportWorkers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				uc := newExampleUsecase(db, log, resolver)
				res, err := uc.ImportExampleCase(runCtx, fixture, caseIDs[i], cibiz.ExampleImportOptions{})
				results[i], errs[i] = res, err
				if err != nil {
					errMu.Lock()
					if rootErr == nil && !errors.Is(err, context.Canceled) {
						rootErr = fmt.Errorf("case %s: %w", caseIDs[i], err)
					}
					errMu.Unlock()
					cancel()
					return
				}
			}
		}()
	}
	go func() {
		defer close(jobs)
		for i := range caseIDs {
			select {
			case jobs <- i:
			case <-runCtx.Done():
				return
			}
		}
	}()
	wg.Wait()
	firstErr := rootErr
	if firstErr == nil {
		for i, err := range errs {
			if err != nil {
				firstErr = fmt.Errorf("case %s: %w", caseIDs[i], err)
				break
			}
		}
	}
	for i, err := range errs {
		if err != nil {
			results[i] = nil
		}
	}
	for _, res := range results {
		report.Add(res)
	}
	if firstErr != nil {
		return report, firstErr
	}
	return report, nil
}

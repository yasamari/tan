package db

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	VectorIndexName               = "image_embeddings_vchord_idx"
	VectorIndexTableName          = "image_embeddings"
	vectorIndexNextName           = "image_embeddings_vchord_idx_next"
	vectorIndexOldName            = "image_embeddings_vchord_idx_old"
	vectorIndexMaintenanceLockKey = int64(0x74616e5f7663686f) // "tan_vcho"

	singleListRowThreshold        int64 = 100_000
	singleListShrinkHysteresis    int64 = 25_000
	vectorGrowthShrinkFactor      int64 = 4
	twoMillionRowThreshold        int64 = 2_000_000
	fiftyMillionRowThreshold      int64 = 50_000_000
	minIVFListsWhenActive               = 200
	minProbesWhenIVFActive              = 10
	expectedBuildMinRowsForProbes       = 1
)

// VectorIndexPlan describes whether and how a VectorChord index should be rebuilt.
type VectorIndexPlan struct {
	NeedsRebuild  bool
	Reason        string
	DesiredLists  []int
	DesiredProbes string
}

// VectorIndexStatus exposes the live state of the image embedding VectorChord index.
type VectorIndexStatus struct {
	IndexName       string    `json:"index_name"`
	IndexExists     bool      `json:"index_exists"`
	IndexValid      bool      `json:"index_valid"`
	CurrentRowCount int64     `json:"current_row_count"`
	IndexedRowCount int64     `json:"indexed_row_count"`
	Lists           []int     `json:"lists"`
	Probes          string    `json:"probes"`
	LastRebuiltAt   time.Time `json:"last_rebuilt_at"`
	NeedsRebuild    bool      `json:"needs_rebuild"`
	RebuildReason   string    `json:"rebuild_reason"`
	DesiredLists    []int     `json:"desired_lists"`
	DesiredProbes   string    `json:"desired_probes"`
}

// VectorIndexMaintenanceResult reports the outcome of a maintenance evaluation/rebuild run.
type VectorIndexMaintenanceResult struct {
	Rebuilt bool               `json:"rebuilt"`
	Reason  string             `json:"reason"`
	Status  *VectorIndexStatus `json:"status"`
}

// VectorIndexRepository inspects and maintains VectorChord indexes on image_embeddings.
type VectorIndexRepository interface {
	GetVectorIndexStatus(ctx context.Context) (*VectorIndexStatus, error)
	MaintainVectorIndex(ctx context.Context, force bool) (*VectorIndexMaintenanceResult, error)
}

// BunVectorIndexRepository implements VectorIndexRepository using PostgreSQL and pgxpool.
type BunVectorIndexRepository struct {
	pool *pgxpool.Pool
}

var _ VectorIndexRepository = (*BunVectorIndexRepository)(nil)

// NewVectorIndexRepository creates a PostgreSQL-backed VectorIndexRepository.
func NewVectorIndexRepository(pool *pgxpool.Pool) *BunVectorIndexRepository {
	return &BunVectorIndexRepository{pool: pool}
}

// CalculateRecommendedLists returns PGSTY-recommended vchordrq `lists` and `probes` values for rowCount.
// See https://vchord.pgsty.com/docs/vchord/usage/indexing/ and VectorChord issue #276.
func CalculateRecommendedLists(rowCount int64) ([]int, string) {
	if rowCount < singleListRowThreshold {
		return nil, ""
	}

	var lists int
	switch {
	case rowCount < twoMillionRowThreshold:
		lists = int(math.Round(float64(rowCount) / 500.0))
		if lists < minIVFListsWhenActive {
			lists = minIVFListsWhenActive
		}
	case rowCount < fiftyMillionRowThreshold:
		lists = int(math.Round(4.0 * math.Sqrt(float64(rowCount))))
	default:
		lists = int(math.Round(8.0 * math.Sqrt(float64(rowCount))))
	}
	if lists < expectedBuildMinRowsForProbes {
		lists = expectedBuildMinRowsForProbes
	}

	probes := int(math.Round(float64(lists) * 0.01))
	if probes < minProbesWhenIVFActive {
		probes = minProbesWhenIVFActive
	}
	if probes > lists {
		probes = lists
	}

	return []int{lists}, strconv.Itoa(probes)
}

// EvaluateVectorIndexPlan applies VectorChord issue #276 heuristics to decide if reindexing is needed.
func EvaluateVectorIndexPlan(
	state VectorIndexState,
	currentRows int64,
	indexExists bool,
	indexValid bool,
	force bool,
) VectorIndexPlan {
	if currentRows < 0 {
		currentRows = 0
	}

	desiredLists, desiredProbes := CalculateRecommendedLists(currentRows)

	if force {
		return VectorIndexPlan{
			NeedsRebuild:  true,
			Reason:        "manual_force",
			DesiredLists:  desiredLists,
			DesiredProbes: desiredProbes,
		}
	}

	if !indexExists || !indexValid {
		return VectorIndexPlan{
			NeedsRebuild:  true,
			Reason:        "index_missing_or_invalid",
			DesiredLists:  desiredLists,
			DesiredProbes: desiredProbes,
		}
	}

	hasIVFLists := len(state.Lists) > 0
	wantsIVFLists := len(desiredLists) > 0

	if !hasIVFLists && wantsIVFLists {
		return VectorIndexPlan{
			NeedsRebuild:  true,
			Reason:        "exceeded_single_list_threshold",
			DesiredLists:  desiredLists,
			DesiredProbes: desiredProbes,
		}
	}

	if hasIVFLists && currentRows < singleListShrinkHysteresis {
		return VectorIndexPlan{
			NeedsRebuild:  true,
			Reason:        "shrunk_below_ivf_threshold",
			DesiredLists:  nil,
			DesiredProbes: "",
		}
	}

	if !hasIVFLists {
		// Single-list default build covers [0, 100k) rows without list-count drift.
		return VectorIndexPlan{
			NeedsRebuild:  false,
			Reason:        "up_to_date",
			DesiredLists:  nil,
			DesiredProbes: "",
		}
	}

	if state.IndexedRowCount <= 0 {
		return VectorIndexPlan{
			NeedsRebuild:  true,
			Reason:        "missing_indexed_row_count",
			DesiredLists:  desiredLists,
			DesiredProbes: desiredProbes,
		}
	}

	if currentRows >= state.IndexedRowCount*vectorGrowthShrinkFactor {
		return VectorIndexPlan{
			NeedsRebuild:  true,
			Reason:        "row_count_grew_4x",
			DesiredLists:  desiredLists,
			DesiredProbes: desiredProbes,
		}
	}

	if currentRows > 0 && state.IndexedRowCount >= currentRows*vectorGrowthShrinkFactor {
		return VectorIndexPlan{
			NeedsRebuild:  true,
			Reason:        "row_count_shrunk_4x",
			DesiredLists:  desiredLists,
			DesiredProbes: desiredProbes,
		}
	}

	return VectorIndexPlan{
		NeedsRebuild:  false,
		Reason:        "up_to_date",
		DesiredLists:  desiredLists,
		DesiredProbes: desiredProbes,
	}
}

// GetVectorIndexStatus returns live row counts, VectorChord index state, and whether maintenance is advised.
func (r *BunVectorIndexRepository) GetVectorIndexStatus(ctx context.Context) (*VectorIndexStatus, error) {
	if r.pool == nil {
		return nil, errors.New("pgx pool is required to inspect vector index status")
	}
	conn, err := r.pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("acquire pgx conn: %w", err)
	}
	defer conn.Release()

	return loadVectorIndexStatus(ctx, conn)
}

// MaintainVectorIndex inspects image_embeddings and, when needed (or forced), builds a fresh
// vchordrq index concurrently and swaps it into place without blocking vector searches.
func (r *BunVectorIndexRepository) MaintainVectorIndex(ctx context.Context, force bool) (*VectorIndexMaintenanceResult, error) {
	if r.pool == nil {
		return nil, errors.New("pgx pool is required to maintain vector index")
	}

	conn, err := r.pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("acquire pgx conn: %w", err)
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, vectorIndexMaintenanceLockKey); err != nil {
		return nil, fmt.Errorf("acquire vector index advisory lock: %w", err)
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, _ = conn.Exec(unlockCtx, `SELECT pg_advisory_unlock($1)`, vectorIndexMaintenanceLockKey)
	}()

	state, currentRows, indexExists, indexValid, err := loadVectorIndexSnapshot(ctx, conn)
	if err != nil {
		return nil, err
	}

	plan := EvaluateVectorIndexPlan(state, currentRows, indexExists, indexValid, force)
	if !plan.NeedsRebuild {
		status := buildVectorIndexStatus(state, currentRows, indexExists, indexValid, plan)
		return &VectorIndexMaintenanceResult{
			Rebuilt: false,
			Reason:  plan.Reason,
			Status:  status,
		}, nil
	}

	if _, err := conn.Exec(ctx, `ANALYZE image_embeddings`); err != nil {
		return nil, fmt.Errorf("analyze image_embeddings before reindex: %w", err)
	}

	if _, err := conn.Exec(ctx, fmt.Sprintf(`DROP INDEX CONCURRENTLY IF EXISTS %s`, vectorIndexNextName)); err != nil {
		return nil, fmt.Errorf("drop stale staging vector index: %w", err)
	}
	if _, err := conn.Exec(ctx, fmt.Sprintf(`DROP INDEX CONCURRENTLY IF EXISTS %s`, vectorIndexOldName)); err != nil {
		return nil, fmt.Errorf("drop stale old vector index: %w", err)
	}

	createSQL := buildCreateVectorIndexConcurrentlySQL(vectorIndexNextName, plan.DesiredLists, plan.DesiredProbes)
	if _, err := conn.Exec(ctx, createSQL); err != nil {
		return nil, fmt.Errorf("create replacement vchordrq index: %w", err)
	}

	nextExists, nextValid, err := lookupIndexValidity(ctx, conn, vectorIndexNextName)
	if err != nil {
		return nil, err
	}
	if !nextExists || !nextValid {
		_, _ = conn.Exec(ctx, fmt.Sprintf(`DROP INDEX CONCURRENTLY IF EXISTS %s`, vectorIndexNextName))
		return nil, fmt.Errorf("newly built index %s is invalid", vectorIndexNextName)
	}

	// Refresh row count after concurrent build completes.
	var builtRowCount int64
	if err := conn.QueryRow(ctx, `SELECT COUNT(*) FROM image_embeddings`).Scan(&builtRowCount); err != nil {
		return nil, fmt.Errorf("count image_embeddings after index build: %w", err)
	}

	tx, err := conn.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin index swap tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, fmt.Sprintf(`ALTER INDEX IF EXISTS %s RENAME TO %s`, VectorIndexName, vectorIndexOldName)); err != nil {
		return nil, fmt.Errorf("rename current vector index to old: %w", err)
	}
	if _, err := tx.Exec(ctx, fmt.Sprintf(`ALTER INDEX %s RENAME TO %s`, vectorIndexNextName, VectorIndexName)); err != nil {
		return nil, fmt.Errorf("rename staging vector index into place: %w", err)
	}

	lists32 := intsToInt32s(plan.DesiredLists)
	if _, err := tx.Exec(ctx, `
		INSERT INTO vector_index_state (
			index_name, table_name, lists, probes, indexed_row_count, last_rebuilt_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, NOW(), NOW())
		ON CONFLICT (index_name) DO UPDATE SET
			table_name = EXCLUDED.table_name,
			lists = EXCLUDED.lists,
			probes = EXCLUDED.probes,
			indexed_row_count = EXCLUDED.indexed_row_count,
			last_rebuilt_at = EXCLUDED.last_rebuilt_at,
			updated_at = EXCLUDED.updated_at
	`, VectorIndexName, VectorIndexTableName, lists32, plan.DesiredProbes, builtRowCount); err != nil {
		return nil, fmt.Errorf("update vector_index_state: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit index swap tx: %w", err)
	}

	if _, err := conn.Exec(ctx, fmt.Sprintf(`DROP INDEX CONCURRENTLY IF EXISTS %s`, vectorIndexOldName)); err != nil {
		return nil, fmt.Errorf("drop previous vector index: %w", err)
	}

	status, err := loadVectorIndexStatus(ctx, conn)
	if err != nil {
		return nil, err
	}
	return &VectorIndexMaintenanceResult{
		Rebuilt: true,
		Reason:  plan.Reason,
		Status:  status,
	}, nil
}

func loadVectorIndexStatus(ctx context.Context, conn *pgxpool.Conn) (*VectorIndexStatus, error) {
	state, currentRows, indexExists, indexValid, err := loadVectorIndexSnapshot(ctx, conn)
	if err != nil {
		return nil, err
	}
	plan := EvaluateVectorIndexPlan(state, currentRows, indexExists, indexValid, false)
	return buildVectorIndexStatus(state, currentRows, indexExists, indexValid, plan), nil
}

func buildVectorIndexStatus(
	state VectorIndexState,
	currentRows int64,
	indexExists bool,
	indexValid bool,
	plan VectorIndexPlan,
) *VectorIndexStatus {
	lists := append([]int(nil), state.Lists...)
	if lists == nil {
		lists = []int{}
	}
	desiredLists := append([]int(nil), plan.DesiredLists...)
	if desiredLists == nil {
		desiredLists = []int{}
	}
	return &VectorIndexStatus{
		IndexName:       state.IndexName,
		IndexExists:     indexExists,
		IndexValid:      indexValid,
		CurrentRowCount: currentRows,
		IndexedRowCount: state.IndexedRowCount,
		Lists:           lists,
		Probes:          state.Probes,
		LastRebuiltAt:   state.LastRebuiltAt,
		NeedsRebuild:    plan.NeedsRebuild,
		RebuildReason:   plan.Reason,
		DesiredLists:    desiredLists,
		DesiredProbes:   plan.DesiredProbes,
	}
}

func loadVectorIndexSnapshot(ctx context.Context, conn *pgxpool.Conn) (VectorIndexState, int64, bool, bool, error) {
	state := VectorIndexState{
		IndexName: VectorIndexName,
		TableName: VectorIndexTableName,
		Lists:     []int{},
	}

	var lists32 []int32
	err := conn.QueryRow(ctx, `
		SELECT index_name, table_name, lists, probes, indexed_row_count, last_rebuilt_at, updated_at
		FROM vector_index_state
		WHERE index_name = $1
	`, VectorIndexName).Scan(
		&state.IndexName,
		&state.TableName,
		&lists32,
		&state.Probes,
		&state.IndexedRowCount,
		&state.LastRebuiltAt,
		&state.UpdatedAt,
	)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return state, 0, false, false, fmt.Errorf("load vector_index_state: %w", err)
	}
	state.Lists = int32sToInts(lists32)

	var currentRows int64
	if err := conn.QueryRow(ctx, `SELECT COUNT(*) FROM image_embeddings`).Scan(&currentRows); err != nil {
		return state, 0, false, false, fmt.Errorf("count image_embeddings: %w", err)
	}

	indexExists, indexValid, err := lookupIndexValidity(ctx, conn, VectorIndexName)
	if err != nil {
		return state, 0, false, false, err
	}
	return state, currentRows, indexExists, indexValid, nil
}

func lookupIndexValidity(ctx context.Context, conn *pgxpool.Conn, indexName string) (bool, bool, error) {
	var valid bool
	err := conn.QueryRow(ctx, `
		SELECT idx.indisvalid
		FROM pg_class c
		JOIN pg_index idx ON idx.indexrelid = c.oid
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = current_schema() AND c.relname = $1
	`, indexName).Scan(&valid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, false, nil
		}
		return false, false, fmt.Errorf("lookup index validity for %s: %w", indexName, err)
	}
	return true, valid, nil
}

func buildCreateVectorIndexConcurrentlySQL(indexName string, lists []int, probes string) string {
	if len(lists) == 0 {
		return fmt.Sprintf(`
CREATE INDEX CONCURRENTLY %s
ON %s USING vchordrq (embedding vector_cosine_ops)
WITH (options = $vchord_opts$
residual_quantization = true
$vchord_opts$)`, indexName, VectorIndexTableName)
	}

	parts := make([]string, len(lists))
	for i, v := range lists {
		parts[i] = strconv.Itoa(v)
	}
	var withClause string
	optionsBody := fmt.Sprintf(`residual_quantization = true
[build.internal]
lists = [%s]
spherical_centroids = true`, strings.Join(parts, ", "))
	if probes != "" {
		withClause = fmt.Sprintf("options = $vchord_opts$\n%s\n$vchord_opts$, probes = '%s'", optionsBody, probes)
	} else {
		withClause = fmt.Sprintf("options = $vchord_opts$\n%s\n$vchord_opts$", optionsBody)
	}

	return fmt.Sprintf(`
CREATE INDEX CONCURRENTLY %s
ON %s USING vchordrq (embedding vector_cosine_ops)
WITH (%s)`, indexName, VectorIndexTableName, withClause)
}

func intsToInt32s(src []int) []int32 {
	if len(src) == 0 {
		return []int32{}
	}
	out := make([]int32, len(src))
	for i, v := range src {
		out[i] = int32(v)
	}
	return out
}

func int32sToInts(src []int32) []int {
	if len(src) == 0 {
		return []int{}
	}
	out := make([]int, len(src))
	for i, v := range src {
		out[i] = int(v)
	}
	return out
}

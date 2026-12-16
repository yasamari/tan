package db

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFormatVector(t *testing.T) {
	s, err := FormatVector([]float32{0.5, -0.25, 1})
	require.NoError(t, err)
	assert.Equal(t, "[0.5,-0.25,1]", s)

	_, err = FormatVector(nil)
	require.Error(t, err)

	_, err = FormatVector([]float32{0.1, float32(math.NaN())})
	require.Error(t, err)

	_, err = FormatVector([]float32{float32(math.Inf(1))})
	require.Error(t, err)
}

func TestCalculateRecommendedLists(t *testing.T) {
	lists, probes := CalculateRecommendedLists(0)
	assert.Empty(t, lists)
	assert.Equal(t, "", probes)

	lists, probes = CalculateRecommendedLists(99_999)
	assert.Empty(t, lists)
	assert.Equal(t, "", probes)

	lists, probes = CalculateRecommendedLists(100_000)
	assert.Equal(t, []int{200}, lists)
	assert.Equal(t, "10", probes)

	lists, probes = CalculateRecommendedLists(1_000_000)
	assert.Equal(t, []int{2000}, lists)
	assert.Equal(t, "20", probes)

	lists, probes = CalculateRecommendedLists(10_000_000)
	assert.Equal(t, []int{12649}, lists)
	assert.Equal(t, "126", probes)

	lists, probes = CalculateRecommendedLists(64_000_000)
	assert.Equal(t, []int{64000}, lists)
	assert.Equal(t, "640", probes)
}

func TestEvaluateVectorIndexPlan(t *testing.T) {
	now := time.Now().UTC()

	t.Run("single-list stays idle below 100k", func(t *testing.T) {
		state := VectorIndexState{
			IndexName:       VectorIndexName,
			TableName:       VectorIndexTableName,
			Lists:           nil,
			IndexedRowCount: 0,
			LastRebuiltAt:   now,
		}
		plan := EvaluateVectorIndexPlan(state, 50_000, true, true, false)
		assert.False(t, plan.NeedsRebuild)
		assert.Equal(t, "up_to_date", plan.Reason)
	})

	t.Run("crossing 100k triggers IVF build", func(t *testing.T) {
		state := VectorIndexState{
			IndexName:       VectorIndexName,
			TableName:       VectorIndexTableName,
			Lists:           nil,
			IndexedRowCount: 0,
		}
		plan := EvaluateVectorIndexPlan(state, 120_000, true, true, false)
		assert.True(t, plan.NeedsRebuild)
		assert.Equal(t, "exceeded_single_list_threshold", plan.Reason)
		assert.Equal(t, []int{240}, plan.DesiredLists)
		assert.Equal(t, "10", plan.DesiredProbes)
	})

	t.Run("issue 276 1M to 2M does not rebuild", func(t *testing.T) {
		state := VectorIndexState{
			IndexName:       VectorIndexName,
			TableName:       VectorIndexTableName,
			Lists:           []int{2000},
			Probes:          "20",
			IndexedRowCount: 1_000_000,
		}
		plan := EvaluateVectorIndexPlan(state, 2_000_000, true, true, false)
		assert.False(t, plan.NeedsRebuild)
		assert.Equal(t, "up_to_date", plan.Reason)
	})

	t.Run("issue 276 1M to 4M rebuilds", func(t *testing.T) {
		state := VectorIndexState{
			IndexName:       VectorIndexName,
			TableName:       VectorIndexTableName,
			Lists:           []int{2000},
			Probes:          "20",
			IndexedRowCount: 1_000_000,
		}
		plan := EvaluateVectorIndexPlan(state, 4_000_000, true, true, false)
		assert.True(t, plan.NeedsRebuild)
		assert.Equal(t, "row_count_grew_4x", plan.Reason)
		assert.Equal(t, []int{8000}, plan.DesiredLists)
		assert.Equal(t, "80", plan.DesiredProbes)
	})

	t.Run("issue 276 1M to 9M rebuilds", func(t *testing.T) {
		state := VectorIndexState{
			IndexName:       VectorIndexName,
			TableName:       VectorIndexTableName,
			Lists:           []int{2000},
			Probes:          "20",
			IndexedRowCount: 1_000_000,
		}
		plan := EvaluateVectorIndexPlan(state, 9_000_000, true, true, false)
		assert.True(t, plan.NeedsRebuild)
		assert.Equal(t, "row_count_grew_4x", plan.Reason)
		assert.Equal(t, []int{12000}, plan.DesiredLists)
		assert.Equal(t, "120", plan.DesiredProbes)
	})

	t.Run("4x shrinkage rebuilds", func(t *testing.T) {
		state := VectorIndexState{
			IndexName:       VectorIndexName,
			TableName:       VectorIndexTableName,
			Lists:           []int{2000},
			Probes:          "20",
			IndexedRowCount: 1_000_000,
		}
		plan := EvaluateVectorIndexPlan(state, 250_000, true, true, false)
		assert.True(t, plan.NeedsRebuild)
		assert.Equal(t, "row_count_shrunk_4x", plan.Reason)
		assert.Equal(t, []int{500}, plan.DesiredLists)
		assert.Equal(t, "10", plan.DesiredProbes)
	})

	t.Run("shrink below hysteresis reverts to single list", func(t *testing.T) {
		state := VectorIndexState{
			IndexName:       VectorIndexName,
			TableName:       VectorIndexTableName,
			Lists:           []int{200},
			Probes:          "10",
			IndexedRowCount: 100_000,
		}
		plan := EvaluateVectorIndexPlan(state, 20_000, true, true, false)
		assert.True(t, plan.NeedsRebuild)
		assert.Equal(t, "shrunk_below_ivf_threshold", plan.Reason)
		assert.Empty(t, plan.DesiredLists)
		assert.Equal(t, "", plan.DesiredProbes)
	})

	t.Run("missing or invalid index triggers rebuild", func(t *testing.T) {
		state := VectorIndexState{
			IndexName: VectorIndexName,
			TableName: VectorIndexTableName,
		}
		plan := EvaluateVectorIndexPlan(state, 100, false, false, false)
		assert.True(t, plan.NeedsRebuild)
		assert.Equal(t, "index_missing_or_invalid", plan.Reason)

		plan = EvaluateVectorIndexPlan(state, 100, true, false, false)
		assert.True(t, plan.NeedsRebuild)
		assert.Equal(t, "index_missing_or_invalid", plan.Reason)
	})

	t.Run("manual force always rebuilds", func(t *testing.T) {
		state := VectorIndexState{
			IndexName:       VectorIndexName,
			TableName:       VectorIndexTableName,
			IndexedRowCount: 50,
		}
		plan := EvaluateVectorIndexPlan(state, 50, true, true, true)
		assert.True(t, plan.NeedsRebuild)
		assert.Equal(t, "manual_force", plan.Reason)
	})
}

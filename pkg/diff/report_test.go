package diff

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestNewReport_EmptyEntriesNotNull(t *testing.T) {
	t.Parallel()

	r := New("solution", "left.yaml", "right.yaml")
	require.NotNil(t, r)
	require.NotNil(t, r.Entries)
	assert.Empty(t, r.Entries)
	assert.Equal(t, "solution", r.Kind)
	assert.Equal(t, "left.yaml", r.LeftRef)
	assert.Equal(t, "right.yaml", r.RightRef)
	assert.False(t, r.HasChanges())

	rawJSON, err := json.Marshal(r)
	require.NoError(t, err)
	assert.Contains(t, string(rawJSON), `"entries":[]`)
	assert.NotContains(t, string(rawJSON), `"entries":null`)
	assert.NotContains(t, string(rawJSON), `"unchanged"`)

	var roundTrip map[string]any
	require.NoError(t, json.Unmarshal(rawJSON, &roundTrip))
	assert.Equal(t, "solution", roundTrip["kind"])
	assert.Equal(t, "left.yaml", roundTrip["leftRef"])
	assert.Equal(t, "right.yaml", roundTrip["rightRef"])
	assert.Equal(t, []any{}, roundTrip["entries"])
}

func TestReport_AddAndStructTagContract(t *testing.T) {
	t.Parallel()

	var nilReport *Report
	nilReport.Add(Entry{Path: "ignored", Kind: ChangeAdded, After: 1})
	assert.False(t, nilReport.HasChanges())

	r := New("snapshot", "", "")
	r.Add(Entry{
		Group: "resolvers",
		Path:  "resolvers.region",
		Kind:  ChangeAdded,
		After: "us-east-1",
	})
	r.Add(Entry{
		Group:  "resolvers",
		Path:   "resolvers.timeout",
		Kind:   ChangeModified,
		Before: 10,
		After:  30,
		Detail: "increased timeout",
	})
	r.Add(Entry{
		Group:  "workflow",
		Path:   "workflow.legacyStep",
		Kind:   ChangeRemoved,
		Before: true,
	})
	r.Add(Entry{
		Group:  "metadata",
		Path:   "metadata.name",
		Kind:   ChangeUnchanged,
		Before: "demo",
		After:  "demo",
	})

	assert.True(t, r.HasChanges())
	assert.Equal(t, Summary{
		Total:     4,
		Added:     1,
		Modified:  1,
		Removed:   1,
		Unchanged: 1,
	}, r.Summary)

	jsonBytes, err := json.Marshal(r)
	require.NoError(t, err)

	var jsonMap map[string]any
	require.NoError(t, json.Unmarshal(jsonBytes, &jsonMap))
	assert.Equal(t, "snapshot", jsonMap["kind"])
	assert.NotContains(t, jsonMap, "leftRef")
	assert.NotContains(t, jsonMap, "rightRef")

	summaryMap := jsonMap["summary"].(map[string]any)
	assert.Equal(t, float64(4), summaryMap["total"])
	assert.Equal(t, float64(1), summaryMap["added"])
	assert.Equal(t, float64(1), summaryMap["modified"])
	assert.Equal(t, float64(1), summaryMap["removed"])
	assert.Equal(t, float64(1), summaryMap["unchanged"])

	yamlBytes, err := yaml.Marshal(r)
	require.NoError(t, err)

	var yamlRoundTrip Report
	require.NoError(t, yaml.Unmarshal(yamlBytes, &yamlRoundTrip))
	assert.Equal(t, r.Kind, yamlRoundTrip.Kind)
	assert.Equal(t, r.Summary, yamlRoundTrip.Summary)
	require.Len(t, yamlRoundTrip.Entries, 4)
	assert.Equal(t, "increased timeout", yamlRoundTrip.Entries[1].Detail)
	assert.Equal(t, "resolvers", yamlRoundTrip.Entries[1].Group)
}

func TestReport_UnchangedOnlyHasNoChanges(t *testing.T) {
	t.Parallel()

	r := &Report{Kind: "document"}
	r.Add(Entry{Path: "a", Kind: ChangeUnchanged, Before: "x", After: "x"})
	assert.Equal(t, 1, r.Summary.Total)
	assert.Equal(t, 1, r.Summary.Unchanged)
	assert.False(t, r.HasChanges())
}

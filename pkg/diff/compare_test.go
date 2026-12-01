package diff

import (
	"encoding/base64"
	"encoding/json"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type sampleService struct {
	Name     string            `json:"name" yaml:"name"`
	Replicas int               `json:"replicas" yaml:"replicas"`
	Healthy  bool              `json:"healthy" yaml:"healthy"`
	Labels   map[string]string `json:"labels,omitempty" yaml:"labels,omitempty"`
}

func makeTestJWT(t *testing.T, claims map[string]any) string {
	t.Helper()
	hdrBytes, err := json.Marshal(map[string]any{"alg": "HS256", "typ": "JWT"})
	require.NoError(t, err)
	claimBytes, err := json.Marshal(claims)
	require.NoError(t, err)
	return "Bearer " +
		base64.RawURLEncoding.EncodeToString(hdrBytes) + "." +
		base64.RawURLEncoding.EncodeToString(claimBytes) + ".sig"
}

func TestCompare_ReorderedMapsAndCrossFormatNumbers(t *testing.T) {
	t.Parallel()

	left := map[string]any{
		"z":    "last",
		"port": int(8080),
		"nested": map[string]any{
			"beta":  int64(42),
			"alpha": uint64(7),
			"ratio": float32(1.5),
		},
	}
	right := map[string]any{
		"nested": map[string]any{
			"alpha": float64(7),
			"beta":  float64(42),
			"ratio": float64(1.5),
		},
		"port": float64(8080),
		"z":    "last",
	}

	rep := Compare(left, right, WithRefs("a.yaml", "b.json"))
	assert.Equal(t, "document", rep.Kind)
	assert.Equal(t, "a.yaml", rep.LeftRef)
	assert.Equal(t, "b.json", rep.RightRef)
	assert.Empty(t, rep.Entries)
	assert.False(t, rep.HasChanges())
}

func TestCompare_NumericEdgeCasesAndTypeMismatches(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		left        any
		right       any
		wantChanged bool
	}{
		{name: "string vs int", left: "8080", right: 8080, wantChanged: true},
		{name: "bool vs int", left: true, right: 1, wantChanged: true},
		{name: "negative int vs uint", left: -1, right: uint(1), wantChanged: true},
		{name: "fractional float vs int", left: 3.14, right: 3, wantChanged: true},
		{name: "large int64 precision mismatch", left: int64(9007199254740993), right: float64(9007199254740992), wantChanged: true},
		{name: "nan equals nan", left: math.NaN(), right: math.NaN(), wantChanged: false},
		{name: "inf vs int", left: math.Inf(1), right: 100, wantChanged: true},
		{name: "bytes equal", left: []byte("abc"), right: []byte("abc"), wantChanged: false},
		{name: "bytes modified", left: []byte("abc"), right: []byte("abd"), wantChanged: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rep := Compare(map[string]any{"v": tc.left}, map[string]any{"v": tc.right})
			assert.Equal(t, tc.wantChanged, rep.HasChanges())
		})
	}
}

func TestCompare_TypedStructsAndNilInputs(t *testing.T) {
	t.Parallel()

	left := []sampleService{
		{Name: "auth", Replicas: 2, Healthy: true, Labels: map[string]string{"tier": "core"}},
		{Name: "billing", Replicas: 1, Healthy: true},
	}
	right := []*sampleService{
		{Name: "auth", Replicas: 4, Healthy: true, Labels: map[string]string{"tier": "core"}},
		{Name: "billing", Replicas: 1, Healthy: false},
	}

	rep := Compare(left, right, WithKind("services"), WithArrayKey("name"))
	assert.Equal(t, "services", rep.Kind)
	require.Len(t, rep.Entries, 2)
	assert.Equal(t, "[name=auth].replicas", rep.Entries[0].Path)
	assert.Equal(t, ChangeModified, rep.Entries[0].Kind)
	assert.Equal(t, "[name=billing].healthy", rep.Entries[1].Path)
	assert.Equal(t, ChangeModified, rep.Entries[1].Kind)

	var nilSlice []sampleService
	emptyRep := Compare(nilSlice, []sampleService{})
	assert.False(t, emptyRep.HasChanges())

	nilVsMap := Compare(nil, map[string]any{"a": 1})
	require.Len(t, nilVsMap.Entries, 1)
	assert.Equal(t, ChangeAdded, nilVsMap.Entries[0].Kind)

	mapVsNil := Compare(map[string]any{"a": 1}, nil)
	require.Len(t, mapVsNil.Entries, 1)
	assert.Equal(t, ChangeRemoved, mapVsNil.Entries[0].Kind)
}

func TestCompare_ArrayKeyAndPositionalFallback(t *testing.T) {
	t.Parallel()

	t.Run("keyed objects avoid cascading positional noise", func(t *testing.T) {
		t.Parallel()
		left := map[string]any{
			"items": []any{
				map[string]any{"name": "auth", "timeout": 10},
				map[string]any{"name": "search", "timeout": 25},
			},
			"tags": []any{"v1", "stable"},
		}
		right := map[string]any{
			"items": []any{
				map[string]any{"name": "gateway", "timeout": 5},
				map[string]any{"name": "auth", "timeout": 30},
				map[string]any{"name": "search", "timeout": 25},
			},
			"tags": []any{"v1", "canary"},
		}

		rep := Compare(left, right, WithArrayKey("name"))
		require.Len(t, rep.Entries, 3)

		byPath := make(map[string]Entry, len(rep.Entries))
		for _, e := range rep.Entries {
			byPath[e.Path] = e
		}

		modAuth, ok := byPath["items[name=auth].timeout"]
		require.True(t, ok)
		assert.Equal(t, ChangeModified, modAuth.Kind)
		assert.Equal(t, 10, modAuth.Before)
		assert.Equal(t, 30, modAuth.After)

		addedGw, ok := byPath["items[name=gateway]"]
		require.True(t, ok)
		assert.Equal(t, ChangeAdded, addedGw.Kind)

		// Scalar slice falls back cleanly to positional indexing even with global WithArrayKey.
		modTag, ok := byPath["tags[1]"]
		require.True(t, ok)
		assert.Equal(t, ChangeModified, modTag.Kind)
		assert.Equal(t, "stable", modTag.Before)
		assert.Equal(t, "canary", modTag.After)
	})

	t.Run("duplicate or missing key falls back to positional", func(t *testing.T) {
		t.Parallel()
		left := map[string]any{
			"items": []any{
				map[string]any{"name": "dup", "v": 1},
				map[string]any{"name": "dup", "v": 2},
			},
		}
		right := map[string]any{
			"items": []any{
				map[string]any{"name": "dup", "v": 1},
				map[string]any{"name": "dup", "v": 9},
			},
		}

		rep := Compare(left, right, WithArrayKey("name"))
		require.Len(t, rep.Entries, 1)
		assert.Equal(t, "items[1].v", rep.Entries[0].Path)
	})

	t.Run("path array keys override global key", func(t *testing.T) {
		t.Parallel()
		left := map[string]any{
			"services": []any{
				map[string]any{"id": 100, "name": "s1", "port": 80},
			},
			"spec": map[string]any{
				"containers": []any{
					map[string]any{"name": "app container", "image": "v1"},
				},
			},
		}
		right := map[string]any{
			"services": []any{
				map[string]any{"id": 100, "name": "s1-renamed", "port": 80},
			},
			"spec": map[string]any{
				"containers": []any{
					map[string]any{"name": "app container", "image": "v2"},
				},
			},
		}

		rep := Compare(
			left,
			right,
			WithArrayKey("name"),
			WithPathArrayKeys(map[string]string{
				"services":     "id",
				"*.containers": "name",
			}),
		)
		require.Len(t, rep.Entries, 2)
		assert.Equal(t, "services[id=100].name", rep.Entries[0].Path)
		assert.Equal(t, `spec.containers[name="app container"].image`, rep.Entries[1].Path)
	})
}

func TestCompare_AutoDecodeNestedJSONAndJWT(t *testing.T) {
	t.Parallel()

	jwtLeft := makeTestJWT(t, map[string]any{"sub": "u1", "role": "viewer", "exp": 1900000000})
	jwtRight := makeTestJWT(t, map[string]any{"sub": "u1", "role": "admin", "exp": 1900000000})

	left := map[string]any{
		"payload": `{"b": 2, "a": 1, "nested": {"timeout": 15}}`,
		"token":   jwtLeft,
	}
	right := map[string]any{
		"payload": `{"a": 1, "b": 2, "nested": {"timeout": 30}}`,
		"token":   jwtRight,
	}

	rawRep := Compare(left, right, WithAutoDecode(false))
	require.Len(t, rawRep.Entries, 2)
	assert.Equal(t, "payload", rawRep.Entries[0].Path)
	assert.Equal(t, "token", rawRep.Entries[1].Path)

	decodedRep := Compare(
		left,
		right,
		WithAutoDecode(true),
		WithIgnorePaths("token.signature"),
	)
	require.Len(t, decodedRep.Entries, 2)
	assert.Equal(t, "payload.nested.timeout", decodedRep.Entries[0].Path)
	assert.Equal(t, float64(15), decodedRep.Entries[0].Before)
	assert.Equal(t, float64(30), decodedRep.Entries[0].After)
	assert.Equal(t, "token.payload.role", decodedRep.Entries[1].Path)
	assert.Equal(t, "viewer", decodedRep.Entries[1].Before)
	assert.Equal(t, "admin", decodedRep.Entries[1].After)

	// Binary []byte leaves remain []byte under WithAutoDecode(true) rather than expanding to []any.
	binLeft := map[string]any{"raw": []byte{0xff, 0x00, 0x01}}
	binRight := map[string]any{"raw": []byte{0xff, 0x00, 0x02}}
	binRep := Compare(binLeft, binRight, WithAutoDecode(true))
	require.Len(t, binRep.Entries, 1)
	assert.Equal(t, []byte{0xff, 0x00, 0x01}, binRep.Entries[0].Before)
	assert.Equal(t, []byte{0xff, 0x00, 0x02}, binRep.Entries[0].After)
}

func TestCompare_IgnorePathsGroupAndIncludeUnchanged(t *testing.T) {
	t.Parallel()

	left := map[string]any{
		"metadata": map[string]any{
			"name":      "api",
			"updatedAt": "2026-01-01T00:00:00Z",
		},
		"spec": map[string]any{
			"replicas": 2,
		},
		"app.io/annotation": "v1",
	}
	right := map[string]any{
		"metadata": map[string]any{
			"name":      "api",
			"updatedAt": "2026-06-01T00:00:00Z",
		},
		"spec": map[string]any{
			"replicas": 3,
		},
		"ephemeral": map[string]any{
			"updatedAt": "2026-06-01T00:00:00Z",
		},
		"app.io/annotation": "v2",
	}

	rep := Compare(
		left,
		right,
		WithIgnorePaths("**.updatedAt"),
		WithGroupTopLevel(true),
		WithIncludeUnchanged(true),
	)

	// "metadata.updatedAt" is ignored and "ephemeral" only had ignored children so it is pruned.
	require.Len(t, rep.Entries, 3)

	assert.Equal(t, Entry{
		Group:  "app.io/annotation",
		Path:   `["app.io/annotation"]`,
		Kind:   ChangeModified,
		Before: "v1",
		After:  "v2",
	}, rep.Entries[0])

	assert.Equal(t, Entry{
		Group:  "metadata",
		Path:   "metadata.name",
		Kind:   ChangeUnchanged,
		Before: "api",
		After:  "api",
	}, rep.Entries[1])

	assert.Equal(t, Entry{
		Group:  "spec",
		Path:   "spec.replicas",
		Kind:   ChangeModified,
		Before: 2,
		After:  3,
	}, rep.Entries[2])
}

func BenchmarkCompare_NestedMaps(b *testing.B) {
	left := map[string]any{
		"metadata": map[string]any{"name": "svc", "env": "staging", "region": "us-east-1"},
		"spec": map[string]any{
			"replicas": 2,
			"ports":    []any{80, 443},
			"limits":   map[string]any{"cpu": "500m", "memory": "256Mi"},
		},
	}
	right := map[string]any{
		"metadata": map[string]any{"name": "svc", "env": "production", "region": "us-east-1"},
		"spec": map[string]any{
			"replicas": 5,
			"ports":    []any{80, 443, 8443},
			"limits":   map[string]any{"cpu": "1000m", "memory": "512Mi"},
		},
	}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = Compare(left, right, WithGroupTopLevel(true))
	}
}

func BenchmarkCompare_KeyedArrayOfObjects(b *testing.B) {
	leftItems := make([]any, 0, 50)
	rightItems := make([]any, 0, 50)
	for i := range 50 {
		name := "svc-" + string(rune('a'+(i%26))) + "-" + string(rune('0'+(i/26)))
		leftItems = append(leftItems, map[string]any{"name": name, "timeout": i * 10, "enabled": true})
		timeout := i * 10
		if i%7 == 0 {
			timeout += 5
		}
		rightItems = append(rightItems, map[string]any{"name": name, "timeout": timeout, "enabled": true})
	}
	left := map[string]any{"items": leftItems}
	right := map[string]any{"items": rightItems}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = Compare(left, right, WithArrayKey("name"), WithGroupTopLevel(true))
	}
}

func TestCompare_IgnorePaths_PrunesModifiedAndNestedContainers(t *testing.T) {
	t.Parallel()

	t.Run("modified subtree type change prunes ignored fields", func(t *testing.T) {
		t.Parallel()
		left := map[string]any{
			"spec": map[string]any{"secret": "x", "keep": 1},
		}
		right := map[string]any{
			"spec": false,
		}
		rep := Compare(left, right, WithIgnorePaths("spec.secret"))
		require.Len(t, rep.Entries, 1)
		assert.Equal(t, ChangeModified, rep.Entries[0].Kind)
		assert.Equal(t, "spec", rep.Entries[0].Path)
		assert.Equal(t, map[string]any{"keep": 1}, rep.Entries[0].Before)
		assert.Equal(t, false, rep.Entries[0].After)
	})

	t.Run("modified subtree where all container fields are ignored keeps empty container", func(t *testing.T) {
		t.Parallel()
		left := map[string]any{
			"spec": map[string]any{"secret": "x"},
		}
		right := map[string]any{
			"spec": false,
		}
		rep := Compare(left, right, WithIgnorePaths("spec.secret"))
		require.Len(t, rep.Entries, 1)
		assert.Equal(t, ChangeModified, rep.Entries[0].Kind)
		assert.Equal(t, map[string]any{}, rep.Entries[0].Before)
		assert.Equal(t, false, rep.Entries[0].After)
	})

	t.Run("deeply nested ignored descendant is pruned from added and removed ancestors", func(t *testing.T) {
		t.Parallel()
		empty := map[string]any{}
		nested := map[string]any{
			"parent": map[string]any{
				"child": map[string]any{
					"visible": 1,
					"secret":  "hidden",
				},
			},
		}

		addedRep := Compare(empty, nested, WithIgnorePaths("parent.child.secret"))
		require.Len(t, addedRep.Entries, 1)
		assert.Equal(t, ChangeAdded, addedRep.Entries[0].Kind)
		assert.Equal(t, "parent", addedRep.Entries[0].Path)
		assert.Equal(t, map[string]any{
			"child": map[string]any{"visible": 1},
		}, addedRep.Entries[0].After)

		removedRep := Compare(nested, empty, WithIgnorePaths("parent.child.secret"))
		require.Len(t, removedRep.Entries, 1)
		assert.Equal(t, ChangeRemoved, removedRep.Entries[0].Kind)
		assert.Equal(t, "parent", removedRep.Entries[0].Path)
		assert.Equal(t, map[string]any{
			"child": map[string]any{"visible": 1},
		}, removedRep.Entries[0].Before)
	})

	t.Run("array pruning validates whole-array identities before choosing keyed paths", func(t *testing.T) {
		t.Parallel()
		dupItems := map[string]any{
			"items": []any{
				map[string]any{"name": "dup", "secret": "s1", "keep": 1},
				map[string]any{"name": "dup", "keep": 2},
			},
		}
		expectedPrunedItems := []any{
			map[string]any{"name": "dup", "keep": 1},
			map[string]any{"name": "dup", "keep": 2},
		}

		// Modified container (array replaced by scalar).
		modRep := Compare(dupItems, map[string]any{"items": false}, WithArrayKey("name"), WithIgnorePaths("items[0].secret"))
		require.Len(t, modRep.Entries, 1)
		assert.Equal(t, ChangeModified, modRep.Entries[0].Kind)
		assert.Equal(t, expectedPrunedItems, modRep.Entries[0].Before)
		assert.Equal(t, false, modRep.Entries[0].After)

		// Added and removed containers with duplicate or incomplete identities also fall back to positional paths.
		addedRep := Compare(map[string]any{}, dupItems, WithArrayKey("name"), WithIgnorePaths("items[0].secret"))
		require.Len(t, addedRep.Entries, 1)
		assert.Equal(t, expectedPrunedItems, addedRep.Entries[0].After)

		missingKeyItems := map[string]any{
			"items": []any{
				map[string]any{"name": "auth", "secret": "s1", "keep": 1},
				map[string]any{"keep": 2},
			},
		}
		removedRep := Compare(missingKeyItems, map[string]any{}, WithArrayKey("name"), WithIgnorePaths("items[0].secret"))
		require.Len(t, removedRep.Entries, 1)
		assert.Equal(t, []any{
			map[string]any{"name": "auth", "keep": 1},
			map[string]any{"keep": 2},
		}, removedRep.Entries[0].Before)

		// Valid unique identities use keyed descendant paths.
		uniqueItems := map[string]any{
			"items": []any{
				map[string]any{"name": "auth", "secret": "s1", "keep": 1},
				map[string]any{"name": "api", "keep": 2},
			},
		}
		keyedRep := Compare(uniqueItems, map[string]any{"items": false}, WithArrayKey("name"), WithIgnorePaths("items[name=auth].secret"))
		require.Len(t, keyedRep.Entries, 1)
		assert.Equal(t, []any{
			map[string]any{"name": "auth", "keep": 1},
			map[string]any{"name": "api", "keep": 2},
		}, keyedRep.Entries[0].Before)
	})

	t.Run("unicode glob patterns match UTF-8 path segments", func(t *testing.T) {
		t.Parallel()
		left := map[string]any{
			"métadata": map[string]any{
				"secret": "old-token",
				"services": []any{
					map[string]any{"id": "api", "port": 8080},
					map[string]any{"id": "auth", "port": 9090},
				},
			},
		}
		right := map[string]any{
			"métadata": map[string]any{
				"secret": "new-token",
				"services": []any{
					map[string]any{"id": "auth", "port": 9090},
					map[string]any{"id": "api", "port": 8443},
				},
			},
		}

		rep := Compare(
			left,
			right,
			WithIgnorePaths("métadata.secret"),
			WithPathArrayKeys(map[string]string{"métadata.*": "id"}),
		)
		require.Len(t, rep.Entries, 1)
		assert.Equal(t, "métadata.services[id=api].port", rep.Entries[0].Path)
		assert.Equal(t, 8080, rep.Entries[0].Before)
		assert.Equal(t, 8443, rep.Entries[0].After)

		globIgnored := Compare(left, right, WithIgnorePaths("métadata.**"))
		assert.Empty(t, globIgnored.Entries)
	})
}

func TestCompare_IgnoreUnderscoreWildcardDoesNotSuppressContainerRoot(t *testing.T) {
	left := map[string]any{"value": 1, "_meta": "old"}
	right := map[string]any{"value": 2, "_meta": "new"}

	rep := Compare(left, right, WithIgnorePaths("_*"))
	require.Len(t, rep.Entries, 1)
	assert.Equal(t, "value", rep.Entries[0].Path)
	assert.Equal(t, ChangeModified, rep.Entries[0].Kind)

	scalarRep := Compare("before", "after", WithIgnorePaths("_*"))
	assert.Empty(t, scalarRep.Entries)
}

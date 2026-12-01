package diff

import (
	"strings"
	"sync"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oakwood-commons/kvx/internal/ui"
)

func TestRender_NoColorGroupedAndEmpty(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "No differences found.\n", Render(nil, RenderOptions{NoColor: true}))

	empty := New("document", "a.yaml", "b.json")
	emptyOut := Render(empty, RenderOptions{NoColor: true})
	assert.Contains(t, emptyOut, "Diff: a.yaml -> b.json")
	assert.Contains(t, emptyOut, "No differences found.")
	assert.NotContains(t, emptyOut, "\x1b[")

	rep := New("solution", "v1.yaml", "v2.yaml")
	rep.Add(Entry{Path: "apiVersion", Kind: ChangeModified, Before: "v1alpha1", After: "v1"})
	rep.Add(Entry{Group: "resolvers", Path: "resolvers.timeout", Kind: ChangeModified, Before: 10, After: 30, Detail: "bumped"})
	rep.Add(Entry{Group: "resolvers", Path: "resolvers.retries", Kind: ChangeAdded, After: 3})
	rep.Add(Entry{Group: "workflow", Path: "workflow.legacy", Kind: ChangeRemoved, Before: true})
	rep.Add(Entry{Group: "workflow", Path: "workflow.name", Kind: ChangeUnchanged, Before: "deploy", After: "deploy"})

	out := Render(rep, RenderOptions{NoColor: true})
	assert.NotContains(t, out, "\x1b[")
	assert.Contains(t, out, "Diff (solution): v1.yaml -> v2.yaml")
	assert.Contains(t, out, `~ apiVersion: "v1alpha1" -> "v1"`)
	assert.Contains(t, out, "resolvers\n")
	assert.Contains(t, out, "  ~ resolvers.timeout: 10 -> 30 (bumped)")
	assert.Contains(t, out, "  + resolvers.retries: 3")
	assert.Contains(t, out, "workflow\n")
	assert.Contains(t, out, "  - workflow.legacy: true")
	assert.Contains(t, out, `  = workflow.name: "deploy"`)
	assert.Contains(t, out, "Summary: 4 changes (+1 added, ~2 modified, -1 removed, =1 unchanged)")
}

func TestRender_WidthClampingAndSingleChangeNoun(t *testing.T) {
	t.Parallel()

	rep := New("document", "", "")
	rep.Add(Entry{
		Path:  "spec.veryLongConfigurationKeyName",
		Kind:  ChangeAdded,
		After: "abcdefghijklmnopqrstuvwxyz0123456789",
	})

	plain := Render(rep, RenderOptions{NoColor: true, Width: 40})
	for line := range strings.SplitSeq(strings.TrimRight(plain, "\n"), "\n") {
		assert.LessOrEqual(t, len(line), 40)
	}
	assert.Contains(t, Render(rep, RenderOptions{NoColor: true}), "Summary: 1 change (")

	colored := Render(rep, RenderOptions{
		NoColor:    false,
		Width:      40,
		AddedColor: lipgloss.Color("114"),
	})
	for line := range strings.SplitSeq(strings.TrimRight(colored, "\n"), "\n") {
		assert.LessOrEqual(t, lipgloss.Width(line), 40)
	}
}

func TestRender_ConcurrentThemesRaceSafe(t *testing.T) {
	cfg, err := ui.EmbeddedDefaultConfig()
	require.NoError(t, err)
	require.NoError(t, ui.InitializeThemes(&cfg))

	rep := Compare(
		map[string]any{"spec": map[string]any{"replicas": 1, "old": true}},
		map[string]any{"spec": map[string]any{"replicas": 3, "new": "enabled"}},
		WithRefs("left.yaml", "right.yaml"),
		WithGroupTopLevel(true),
	)

	themes := []string{"dark", "warm", "cool", "midnight"}
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		themeName := themes[i%len(themes)]
		go func(tn string) {
			defer wg.Done()
			rendered := Render(rep, RenderOptions{
				ThemeName: tn,
				Width:     72,
			})
			assert.Contains(t, rendered, "spec.replicas")
		}(themeName)
	}
	wg.Wait()
}

func BenchmarkRender(b *testing.B) {
	rep := Compare(
		map[string]any{
			"metadata": map[string]any{"name": "svc", "env": "staging"},
			"spec":     map[string]any{"replicas": 2, "image": "app:1.0", "legacy": true},
		},
		map[string]any{
			"metadata": map[string]any{"name": "svc", "env": "prod"},
			"spec":     map[string]any{"replicas": 4, "image": "app:2.0", "canary": true},
		},
		WithRefs("a.yaml", "b.yaml"),
		WithGroupTopLevel(true),
	)

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = Render(rep, RenderOptions{NoColor: false})
	}
}

func TestClampANSIWithEllipsis_WideRuneStopsAppendingLaterRunes(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "...", clampANSIWithEllipsis("界ab", 4))
	assert.Equal(t, "x...", clampANSIWithEllipsis("x界ab", 5))

	styled := clampANSIWithEllipsis("\x1b[32mx界ab\x1b[0m", 5)
	assert.Equal(t, "\x1b[32mx\x1b[0m\x1b[0m...", styled)
	assert.NotContains(t, styled, "a")
}

func TestRender_EscapesControlCharactersInGroupHeadingsAndMetadata(t *testing.T) {
	t.Parallel()

	left := map[string]any{
		"\x1b[2J": map[string]any{"x": 1},
	}
	right := map[string]any{
		"\x1b[2J": map[string]any{"x": 2},
		"osc":     map[string]any{"nested": "\u009b31mred"},
	}
	rep := Compare(
		left,
		right,
		WithRefs("left\x1b]0;pwn\x07.json", "right.json"),
		WithGroupTopLevel(true),
	)
	rep.Entries[0].Detail = "note\x1b[31m"

	plain := Render(rep, RenderOptions{NoColor: true})
	assert.NotContains(t, plain, "\x1b")
	assert.NotContains(t, plain, "\x07")
	assert.NotContains(t, plain, "\u009b")
	assert.Contains(t, plain, `\x1b[2J`)
	assert.Contains(t, plain, `left\x1b]0;pwn\a.json`)
	assert.Contains(t, plain, `note\x1b[31m`)
}

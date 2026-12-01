package cmd

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oakwood-commons/kvx/pkg/diff"
)

func execDiffCmd(t *testing.T, stdin string, args ...string) (string, string, error) {
	t.Helper()
	c := newDiffCmd()
	var stdout, stderr bytes.Buffer
	c.SetOut(&stdout)
	c.SetErr(&stderr)
	if stdin != "" {
		c.SetIn(strings.NewReader(stdin))
	} else {
		c.SetIn(strings.NewReader(""))
	}
	c.SetArgs(args)
	err := c.Execute()
	return stdout.String(), stderr.String(), err
}

func writeTempFixture(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(p, []byte(content), 0o600))
	return p
}

func buildTestBearerJWT(t *testing.T, claims map[string]any) string {
	t.Helper()
	hdr, err := json.Marshal(map[string]any{"alg": "HS256", "typ": "JWT"})
	require.NoError(t, err)
	body, err := json.Marshal(claims)
	require.NoError(t, err)
	return "Bearer " +
		base64.RawURLEncoding.EncodeToString(hdr) + "." +
		base64.RawURLEncoding.EncodeToString(body) + ".sig"
}

func TestDiffCmd_CrossFormatExitCodeAndStdin(t *testing.T) {
	dir := t.TempDir()

	yamlPath := writeTempFixture(t, dir, "a.yaml", strings.Join([]string{
		"port: 8080",
		"service:",
		"  name: gateway",
		"  healthy: true",
	}, "\n")+"\n")

	jsonSamePath := writeTempFixture(t, dir, "same.json", `{"service":{"healthy":true,"name":"gateway"},"port":8080}`)
	jsonChangedPath := writeTempFixture(t, dir, "changed.json", `{"service":{"healthy":false,"name":"gateway"},"port":9090,"extra":"new"}`)

	// Identical across YAML and reordered JSON: exit code 0 with --exit-code.
	out, errOut, err := execDiffCmd(t, "", yamlPath, jsonSamePath, "--exit-code", "--no-color")
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.Contains(t, out, "No differences found.")

	// Differences with --exit-code: exit code 1 without stderr noise.
	out, errOut, err = execDiffCmd(t, "", yamlPath, jsonChangedPath, "--exit-code", "--no-color")
	require.Error(t, err)
	var coded ExitCodeError
	require.True(t, errors.As(err, &coded))
	assert.Equal(t, 1, coded.ExitCode())
	assert.Empty(t, errOut)
	assert.Contains(t, out, "port: 8080 -> 9090")
	assert.Contains(t, out, "service.healthy: true -> false")
	assert.Contains(t, out, `+ extra: "new"`)

	// Single-side "-" stdin on left.
	out, errOut, err = execDiffCmd(t, `{"port":8080,"service":{"name":"gateway","healthy":false}}`, "-", jsonSamePath, "--no-color")
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.Contains(t, out, "service.healthy: false -> true")

	// Single-side "-" stdin on right.
	out, errOut, err = execDiffCmd(t, `{"port":8080,"service":{"name":"gateway","healthy":true}}`, yamlPath, "-", "--exit-code", "--no-color")
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.Contains(t, out, "No differences found.")

	// Both sides "-" rejected with exit code 2.
	_, errOut, err = execDiffCmd(t, `{}`, "-", "-")
	require.Error(t, err)
	require.True(t, errors.As(err, &coded))
	assert.Equal(t, 2, coded.ExitCode())
	assert.Contains(t, errOut, "at most one side")
}

func TestDiffCmd_ArrayKeyAutoDecodeAndIgnorePath(t *testing.T) {
	dir := t.TempDir()

	jwtLeft := buildTestBearerJWT(t, map[string]any{"sub": "svc-1", "scope": "read"})
	jwtRight := buildTestBearerJWT(t, map[string]any{"sub": "svc-1", "scope": "admin"})

	leftObj := map[string]any{
		"metadata": map[string]any{"updatedAt": "2026-01-01T00:00:00Z"},
		"token":    jwtLeft,
		"config":   `{"retries":2,"mode":"fast"}`,
		"items": []any{
			map[string]any{"name": "auth", "timeout": 10},
			map[string]any{"name": "billing", "timeout": 20},
		},
	}
	rightObj := map[string]any{
		"metadata": map[string]any{"updatedAt": "2026-02-01T00:00:00Z"},
		"token":    jwtRight,
		"config":   `{"mode":"fast","retries":5}`,
		"items": []any{
			map[string]any{"name": "edge", "timeout": 5},
			map[string]any{"name": "auth", "timeout": 30},
			map[string]any{"name": "billing", "timeout": 20},
		},
	}

	leftBytes, err := json.Marshal(leftObj)
	require.NoError(t, err)
	rightBytes, err := json.Marshal(rightObj)
	require.NoError(t, err)

	leftPath := writeTempFixture(t, dir, "left.json", string(leftBytes))
	rightPath := writeTempFixture(t, dir, "right.json", string(rightBytes))

	out, errOut, err := execDiffCmd(
		t, "",
		leftPath, rightPath,
		"--auto-decode", "eager",
		"--array-key", "name",
		"--ignore-path", "metadata.updatedAt",
		"--ignore-path", "token.signature",
		"-o", "json",
	)
	require.NoError(t, err)
	assert.Empty(t, errOut)

	var report diff.Report
	require.NoError(t, json.Unmarshal([]byte(out), &report))
	assert.Equal(t, 4, report.Summary.Total)
	assert.Equal(t, 1, report.Summary.Added)
	assert.Equal(t, 3, report.Summary.Modified)

	paths := make([]string, 0, len(report.Entries))
	for _, e := range report.Entries {
		paths = append(paths, e.Path)
	}
	assert.Equal(t, []string{
		"config.retries",
		"items[name=auth].timeout",
		"items[name=edge]",
		"token.payload.scope",
	}, paths)
}

func TestDiffCmd_OutputFormatsAndCELFiltering(t *testing.T) {
	dir := t.TempDir()
	leftPath := writeTempFixture(t, dir, "left.yaml", "a: 1\nb: old\nc: gone\n")
	rightPath := writeTempFixture(t, dir, "right.yaml", "a: 1\nb: new\nd: added\n")

	formats := []string{"text", "yaml", "table", "list", "tree", "csv", "toml"}
	for _, fmtName := range formats {
		t.Run("format_"+fmtName, func(t *testing.T) {
			out, errOut, err := execDiffCmd(t, "", leftPath, rightPath, "-o", fmtName, "--no-color")
			require.NoError(t, err)
			assert.Empty(t, errOut)
			assert.NotEmpty(t, out)
		})
	}

	// Filter entries with -w and project with -e.
	out, errOut, err := execDiffCmd(
		t, "",
		leftPath, rightPath,
		"-w", `_.kind == "modified"`,
		"-e", `_.entries[0].path`,
		"--no-color",
	)
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.Equal(t, "b\n", out)

	// Entries-oriented format (-o table) with -e over flattened entries.
	tableOut, errOut, err := execDiffCmd(
		t, "",
		leftPath, rightPath,
		"-o", "table",
		"-e", `_.filter(x, x.kind == "added")`,
		"--no-color",
	)
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.Contains(t, tableOut, "added")
}

func TestDiffCmd_SnapshotAndKeyPressModes(t *testing.T) {
	dir := t.TempDir()
	leftPath := writeTempFixture(t, dir, "left.yaml", "spec:\n  replicas: 2\n  legacy: true\n")
	rightPath := writeTempFixture(t, dir, "right.yaml", "spec:\n  replicas: 5\n  canary: true\n")

	// Wide snapshot + vim 'c' cycle -> modified.
	wideOut, errOut, err := execDiffCmd(
		t, "",
		leftPath, rightPath,
		"--snapshot", "--no-color",
		"--width", "100", "--height", "26",
		"--press", "c",
	)
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.Contains(t, wideOut, "[kind: modified]")
	assert.Contains(t, wideOut, "Before")
	assert.Contains(t, wideOut, "After")

	// Narrow snapshot (< 90 cols) stacks Before: and After:.
	narrowOut, errOut, err := execDiffCmd(
		t, "",
		leftPath, rightPath,
		"--snapshot", "--no-color",
		"--width", "70", "--height", "26",
	)
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.Contains(t, narrowOut, "Before:")
	assert.Contains(t, narrowOut, "After:")

	// Emacs mode --press "<Alt+c>".
	emacsOut, errOut, err := execDiffCmd(
		t, "",
		leftPath, rightPath,
		"--snapshot", "--no-color",
		"--width", "100", "--height", "26",
		"--keymap", "emacs",
		"--press", "<Alt+c><Alt+c>",
	)
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.Contains(t, emacsOut, "[kind: added]")

	// Function mode --press "<F8>".
	fnOut, errOut, err := execDiffCmd(
		t, "",
		leftPath, rightPath,
		"--snapshot", "--no-color",
		"--width", "100", "--height", "26",
		"--keymap", "function",
		"--press", "<F8><F8><F8>",
	)
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.Contains(t, fnOut, "[kind: removed]")
}

func TestDiffCmd_ErrorValidationDoesNotMutateRootGlobals(t *testing.T) {
	origOutput := output
	origInteractive := interactive
	origNoColor := noColor

	_, errOut, err := execDiffCmd(t, "", "only-one-file.yaml")
	require.Error(t, err)
	var coded ExitCodeError
	require.True(t, errors.As(err, &coded))
	assert.Equal(t, 2, coded.ExitCode())
	assert.Contains(t, errOut, "accepts 2 arg(s)")

	_, errOut, err = execDiffCmd(t, "", "a.yaml", "b.yaml", "-o", "bogus")
	require.Error(t, err)
	assert.Contains(t, errOut, "invalid output format")

	_, errOut, err = execDiffCmd(t, "", "a.yaml", "b.yaml", "--auto-decode", "bogus")
	require.Error(t, err)
	assert.Contains(t, errOut, "invalid --auto-decode")

	_, errOut, err = execDiffCmd(t, "", "a.yaml", "b.yaml", "--keymap", "bogus")
	require.Error(t, err)
	assert.Contains(t, errOut, "invalid --keymap")

	_, errOut, err = execDiffCmd(t, "", "a.yaml", "b.yaml", "--path-array-key", "invalid_no_equals")
	require.Error(t, err)
	assert.Contains(t, errOut, "invalid --path-array-key")

	assert.Equal(t, origOutput, output)
	assert.Equal(t, origInteractive, interactive)
	assert.Equal(t, origNoColor, noColor)
}

func TestDiffCmd_KeyedPathArrayKeyOverrideAndCSVStdin(t *testing.T) {
	dir := t.TempDir()
	leftPath := filepath.Join(dir, "left.yaml")
	rightPath := filepath.Join(dir, "right.yaml")

	leftYAML := `spec:
  containers:
    - name: api
      ports:
        - port: 8080
          protocol: TCP
        - port: 9090
          protocol: TCP
"a=b":
  items:
    - id: one
      val: 1
`
	rightYAML := `spec:
  containers:
    - name: api
      ports:
        - port: 9090
          protocol: TCP
        - port: 8080
          protocol: UDP
"a=b":
  items:
    - id: one
      val: 2
`
	require.NoError(t, os.WriteFile(leftPath, []byte(leftYAML), 0o600))
	require.NoError(t, os.WriteFile(rightPath, []byte(rightYAML), 0o600))

	jsonOut, errOut, err := execDiffCmd(
		t, "",
		leftPath, rightPath,
		"-o", "json",
		"--array-key", "name",
		"--path-array-key", "spec.containers[name=api].ports=port",
		"--path-array-key", `["a=b"].items=id`,
	)
	require.NoError(t, err)
	assert.Empty(t, errOut)

	var rep diff.Report
	require.NoError(t, json.Unmarshal([]byte(jsonOut), &rep))
	require.Len(t, rep.Entries, 2)
	paths := []string{rep.Entries[0].Path, rep.Entries[1].Path}
	assert.Contains(t, paths, "spec.containers[name=api].ports[port=8080].protocol")
	assert.Contains(t, paths, `["a=b"].items[id=one].val`)

	// Piping CSV via stdin against an identical CSV file must match with exit code 0.
	csvPath := filepath.Join(dir, "services.csv")
	csvBody := "name,port\nauth,80\napi,8080\n"
	require.NoError(t, os.WriteFile(csvPath, []byte(csvBody), 0o600))

	csvOut, errOut, err := execDiffCmd(t, csvBody, csvPath, "-", "--no-color", "--exit-code")
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.Contains(t, csvOut, "No differences found.")
}

func TestDiffCmd_KeyModeEnvThemeAndSnapshotProjection(t *testing.T) {
	dir := t.TempDir()
	leftPath := filepath.Join(dir, "left.yaml")
	rightPath := filepath.Join(dir, "right.yaml")
	require.NoError(t, os.WriteFile(leftPath, []byte("a: 1\nremoved_key: old\n"), 0o600))
	require.NoError(t, os.WriteFile(rightPath, []byte("a: 2\nadded_key: new\n"), 0o600))

	// KVX_KEY_MODE is honored when --keymap is not set.
	t.Setenv("KVX_KEY_MODE", "emacs")
	emacsSnap, errOut, err := execDiffCmd(
		t, "",
		leftPath, rightPath,
		"--snapshot", "--no-color",
		"--width", "100", "--height", "24",
		"--press", "<Alt+c>",
	)
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.Contains(t, emacsSnap, "[kind: modified]")

	t.Setenv("KVX_KEY_MODE", "function")
	fnSnap, errOut, err := execDiffCmd(
		t, "",
		leftPath, rightPath,
		"--snapshot", "--no-color",
		"--width", "100", "--height", "24",
		"--press", "<F8>",
	)
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.Contains(t, fnSnap, "[kind: modified]")

	t.Setenv("KVX_KEY_MODE", "")

	// --theme is preserved across snapshot rendering.
	warmSnap, errOut, err := execDiffCmd(
		t, "",
		leftPath, rightPath,
		"--snapshot",
		"--theme", "warm",
		"--width", "100", "--height", "24",
	)
	require.NoError(t, err)
	assert.Empty(t, errOut)

	coolSnap, errOut, err := execDiffCmd(
		t, "",
		leftPath, rightPath,
		"--snapshot",
		"--theme", "cool",
		"--width", "100", "--height", "24",
	)
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.NotEqual(t, warmSnap, coolSnap)

	// --snapshot evaluates -e projection while keeping the original report as m.Root.
	projSnap, errOut, err := execDiffCmd(
		t, "",
		leftPath, rightPath,
		"--snapshot", "--no-color",
		"--width", "100", "--height", "24",
		"-e", `_.entries.filter(x, x.kind == "modified")`,
	)
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.Contains(t, projSnap, "diff: 1/1")
	assert.NotContains(t, projSnap, "added_key")
	assert.NotContains(t, projSnap, "removed_key")

	// Subsequent startup keys still resolve against the full original diff report root.
	rootFollowupSnap, errOut, err := execDiffCmd(
		t, "",
		leftPath, rightPath,
		"--snapshot", "--no-color",
		"--width", "100", "--height", "24",
		"-e", `_.entries.filter(x, x.kind == "modified")`,
		"--press", "v:<Ctrl+u>_.summary<Enter>",
	)
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.Contains(t, rootFollowupSnap, "total")
	assert.Contains(t, rootFollowupSnap, "3")

	// Drilling into a projected subtree in raw view ('vl') resolves against the projected path/result.
	drillPathSnap, errOut, err := execDiffCmd(
		t, "",
		leftPath, rightPath,
		"--snapshot", "--no-color",
		"--width", "100", "--height", "24",
		"-e", "_.entries",
		"--press", "vl",
	)
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.NotContains(t, drillPathSnap, "Error:")
	assert.Contains(t, drillPathSnap, "_.entries[0]")
	assert.Contains(t, drillPathSnap, "map: 1/5")

	drillFilterSnap, errOut, err := execDiffCmd(
		t, "",
		leftPath, rightPath,
		"--snapshot", "--no-color",
		"--width", "100", "--height", "24",
		"-e", `_.entries.filter(x, x.kind == "modified")`,
		"--press", "vl",
	)
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.NotContains(t, drillFilterSnap, "Error:")
	assert.Contains(t, drillFilterSnap, `(_.entries.filter(x, x.kind == "modified"))[0].after`)
	assert.Contains(t, drillFilterSnap, "map: 1/5")

	// Quitting ('q' and '<F10>') after projected raw-view drill-down validates cleanly without error.
	drillQuitSnap, errOut, err := execDiffCmd(
		t, "",
		leftPath, rightPath,
		"--snapshot", "--no-color",
		"--width", "120", "--height", "24",
		"-e", `_.entries.filter(x, x.kind == "modified")`,
		"--press", "vlq",
	)
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.NotContains(t, drillQuitSnap, "Error:")
	assert.NotContains(t, drillQuitSnap, "explore expression error")

	drillF10Snap, errOut, err := execDiffCmd(
		t, "",
		leftPath, rightPath,
		"--snapshot", "--no-color",
		"--width", "120", "--height", "24",
		"-e", `_.entries.filter(x, x.kind == "modified")`,
		"--press", "vl<F10>",
	)
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.NotContains(t, drillF10Snap, "Error:")
	assert.NotContains(t, drillF10Snap, "explore expression error")

	// Navigating back ('h') from a drilled-in projected CEL entry returns to the filtered list.
	drillBackSnap, errOut, err := execDiffCmd(
		t, "",
		leftPath, rightPath,
		"--snapshot", "--no-color",
		"--width", "100", "--height", "24",
		"-e", `_.entries.filter(x, x.kind == "modified")`,
		"--press", "vlh",
	)
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.NotContains(t, drillBackSnap, "Error:")
	assert.Contains(t, drillBackSnap, "list: 1/1")

	// Invalid -e expression in --snapshot fails with exit code 2.
	_, errOut, err = execDiffCmd(
		t, "",
		leftPath, rightPath,
		"--snapshot", "--no-color",
		"-e", "_.broken(",
	)
	require.Error(t, err)
	var coded ExitCodeError
	require.True(t, errors.As(err, &coded))
	assert.Equal(t, 2, coded.ExitCode())
	assert.Contains(t, errOut, "explore expression error")
}

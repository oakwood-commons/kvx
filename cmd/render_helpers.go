package cmd

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/oakwood-commons/kvx/internal/formatter"
	ui "github.com/oakwood-commons/kvx/internal/ui"
	"github.com/oakwood-commons/kvx/pkg/tui"
)

func isSupportedCardNodeCLI(node any) bool {
	if node == nil {
		return false
	}
	if isStringKeyMapCLI(node) {
		return true
	}
	rv := reflect.ValueOf(node)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return false
	}
	for i := range rv.Len() {
		if !isStringKeyMapCLI(rv.Index(i).Interface()) {
			return false
		}
	}
	return true
}

// renderCardCLI renders node as an unclipped, bordered x-kvx-detail card using tui.RenderCard.
// Returns ("", false) when no detail schema is present or node is not an object/object-slice.
func renderCardCLI(node any, ds *tui.DisplaySchema, tableOpts formatter.TableFormatOptions, width int, noColor bool, appName string) (string, bool) {
	if ds == nil || ds.Detail == nil || !isSupportedCardNodeCLI(node) {
		return "", false
	}
	dsMerged := ui.MergeDisplaySchemaColumnHints(ds, tableOpts.ColumnHints)
	out := tui.RenderCard(node, tui.TableOptions{
		Width:         width,
		NoColor:       noColor,
		Borderless:    false,
		AppName:       appName,
		Schema:        dsMerged,
		SummaryFooter: tableOpts.SummaryFooter,
	})
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return out, true
}

// renderPlainTextStatus renders the status screen data as formatted plain text
// for non-interactive CLI output. Returns the rendered text and true if a status
// schema was applied, or ("", false) if no status schema is present.
func renderPlainTextStatus(data any, ds *ui.DisplaySchema) (string, bool) {
	if ds == nil || ds.Status == nil {
		return "", false
	}
	sc := ds.Status
	dataMap, ok := data.(map[string]any)
	if !ok {
		return "", false
	}

	var lines []string

	// Title
	if sc.TitleField != "" {
		if val, ok := dataMap[sc.TitleField]; ok {
			lines = append(lines, fmt.Sprintf("%v", val))
			lines = append(lines, "")
		}
	}

	// Messages
	if sc.MessageField != "" {
		if val, ok := dataMap[sc.MessageField]; ok {
			switch v := val.(type) {
			case string:
				lines = append(lines, "  "+v)
			case []any:
				for _, item := range v {
					lines = append(lines, fmt.Sprintf("  %v", item))
				}
			default:
				lines = append(lines, fmt.Sprintf("  %v", v))
			}
			lines = append(lines, "")
		}
	}

	// Display fields — labeled key-value pairs
	for _, df := range sc.DisplayFields {
		if df.Field == "" {
			continue
		}
		val, ok := dataMap[df.Field]
		if !ok {
			continue
		}
		v := fmt.Sprintf("%v", val)
		if isURL(v) {
			v = ansi.SetHyperlink(v) + v + ansi.ResetHyperlink()
		}
		lines = append(lines, fmt.Sprintf("  %s: %s", df.Label, v))
	}
	if len(sc.DisplayFields) > 0 {
		lines = append(lines, "")
	}

	// Wait message (if configured)
	if sc.WaitMessage != "" {
		lines = append(lines, "  "+sc.WaitMessage)
		lines = append(lines, "")
	}

	return strings.Join(lines, "\n"), true
}

// renderPlainTextForm renders a standalone x-kvx-form schema summary (masking secret
// values and assembling the masked command preview) when invoked non-interactively.
func renderPlainTextForm(data any, ds *ui.DisplaySchema) (string, bool) {
	resolvedFields, cmdStr, ok := ui.ResolvePlainTextForm(data, ds)
	if !ok {
		return "", false
	}
	fc := ds.Form

	var lines []string
	title := strings.TrimSpace(fc.Title)
	if title == "" {
		title = strings.TrimSpace(fc.Target)
	}
	if title != "" {
		lines = append(lines, formatter.EscapeControlChars(title))
	}
	if strings.TrimSpace(fc.Description) != "" {
		lines = append(lines, "  "+formatter.EscapeControlChars(strings.TrimSpace(fc.Description)))
	}
	if len(lines) > 0 {
		lines = append(lines, "")
	}

	for _, rf := range resolvedFields {
		f := rf.Schema
		label := f.Title
		if label == "" {
			label = f.Name
		}
		req := ""
		if f.Required {
			req = " *"
		}

		line := fmt.Sprintf("  %s%s (%s)", formatter.EscapeControlChars(label), req, formatter.EscapeControlChars(f.Type))
		if rf.HasValue {
			line += ": " + rf.DisplayVal
		}
		lines = append(lines, line)
	}
	if strings.TrimSpace(cmdStr) != "" {
		lines = append(lines, "", "  Command: "+formatter.EscapeControlChars(strings.TrimSpace(cmdStr)))
	}
	lines = append(lines, "")
	return strings.Join(lines, "\n"), true
}

// isURL returns true if the value looks like an HTTP or HTTPS URL.
func isURL(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

// renderSnapshotOutput centralizes snapshot sizing, help loading, and model configuration.
func renderSnapshotOutput(cfg ui.ThemeConfigFile, renderRoot interface{}, root interface{}, appName string, startKeys []string, expr string, noColor bool, widthFlag, heightFlag int, detectedW, detectedH int, configPath string, debugLog bool, dc *debugCollector, debugLabel string, keyMode ui.KeyMode) string {
	sizing := resolveSnapshotSize(widthFlag, heightFlag, detectedW, detectedH)
	if debugLog && dc != nil {
		if debugLabel != "" {
			dc.Printf("DBG: Snapshot size resolved (%s): width=%d height=%d (flag width=%d height=%d, detected width=%d height=%d)\n", debugLabel, sizing.Width, sizing.Height, widthFlag, heightFlag, sizing.DetectedWidth, sizing.DetectedHeight)
		} else {
			dc.Printf("DBG: Snapshot size resolved: width=%d height=%d (flag width=%d height=%d, detected width=%d height=%d)\n", sizing.Width, sizing.Height, widthFlag, heightFlag, sizing.DetectedWidth, sizing.DetectedHeight)
		}
	}

	helpTitle, helpText := loadHelp(configPath, keyMode)
	return renderSnapshotView(renderRoot, root, appName, helpTitle, helpText, startKeys, expr, noColor, sizing, parsedColumnHints, func(m *ui.Model) {
		applySnapshotConfigToModel(m, cfg)
		if len(parsedColumnHints) > 0 {
			m.ColumnHints = parsedColumnHints
		}
		if parsedDisplaySchema != nil {
			m.DisplaySchema = ui.MergeDisplaySchemaColumnHints(parsedDisplaySchema, parsedColumnHints)
		}
	})
}

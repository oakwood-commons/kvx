package formatter

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

// Semantic format constants supported via x-kvx-format / ColumnHint.Format.
const (
	SemanticFormatStatus       = "status"
	SemanticFormatBar          = "bar"
	SemanticFormatDuration     = "duration"
	SemanticFormatRelativeTime = "relative-time"
	SemanticFormatBytes        = "bytes"
)

const meterBarCells = 10

// FormatSemanticValue transforms a stringified cell value into its display text
// according to hint.Format before column-width measurement and truncation.
// Returns plain text with zero ANSI escapes.
func FormatSemanticValue(raw string, hint ColumnHint, noColor bool) string {
	return formatSemanticValueAt(raw, hint, noColor, time.Now())
}

func formatSemanticValueAt(raw string, hint ColumnHint, noColor bool, now time.Time) string {
	if raw == "" || hint.Format == "" {
		return raw
	}
	switch hint.Format {
	case SemanticFormatStatus:
		return raw
	case SemanticFormatBar:
		return formatMeterBarText(raw, hint.Min, hint.Max, noColor)
	case SemanticFormatDuration:
		return formatDurationText(raw)
	case SemanticFormatRelativeTime:
		return formatRelativeTimeAt(raw, now)
	case SemanticFormatBytes:
		return formatBytesText(raw)
	default:
		return raw
	}
}

// StyleSemanticCell applies theme colors to an already-padded cell string when
// noColor is false. When noColor is true, paddedCell is returned unchanged with
// zero ANSI escape sequences.
func StyleSemanticCell(paddedCell, raw string, hint ColumnHint, noColor bool, styles RenderStyles) string {
	if noColor {
		return paddedCell
	}
	switch hint.Format {
	case SemanticFormatStatus:
		if strings.TrimSpace(raw) == "" {
			return styles.Value.Render(paddedCell)
		}
		return StatusStyleForValue(raw, styles).Render(paddedCell)
	case SemanticFormatBar:
		return styleMeterBarCell(paddedCell, styles)
	default:
		return styles.Value.Render(paddedCell)
	}
}

// StatusStyleForValue maps a status token to the corresponding semantic style
// on RenderStyles (StatusSuccess, StatusColor, StatusError, DebugColor),
// falling back to styles.Value for unrecognized values.
func StatusStyleForValue(raw string, styles RenderStyles) lipgloss.Style {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "succeeded", "authenticated", "clean", "healthy", "pass", "passed",
		"ready", "ok", "active", "complete", "completed", "online", "up", "valid", "enabled":
		return styles.StatusSuccess
	case "running", "in_progress", "in-progress", "pending", "warning", "warn",
		"degraded", "starting", "updating", "syncing", "queued", "waiting":
		return styles.StatusColor
	case "failed", "fail", "error", "err", "unhealthy", "expired", "critical",
		"offline", "down", "invalid", "rejected", "stopped", "terminated", "crashloopbackoff":
		return styles.StatusError
	case "skipped", "unknown", "not authenticated", "not_authenticated",
		"unauthenticated", "none", "disabled", "inactive", "n/a", "cancelled", "canceled", "draft":
		return styles.DebugColor
	default:
		return styles.Value
	}
}

func formatMeterBarText(raw string, minBound, maxBound *float64, noColor bool) string {
	trimmed := strings.TrimSpace(raw)
	val, err := strconv.ParseFloat(trimmed, 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
		return raw
	}
	if minBound == nil || maxBound == nil {
		return raw
	}
	minVal, maxVal := *minBound, *maxBound
	if math.IsNaN(minVal) || math.IsNaN(maxVal) || math.IsInf(minVal, 0) || math.IsInf(maxVal, 0) || maxVal <= minVal {
		return raw
	}

	clamped := val
	if clamped < minVal {
		clamped = minVal
	}
	if clamped > maxVal {
		clamped = maxVal
	}

	ratio := (clamped - minVal) / (maxVal - minVal)
	filled := int(math.Round(ratio * meterBarCells))
	if filled < 0 {
		filled = 0
	}
	if filled > meterBarCells {
		filled = meterBarCells
	}
	pct := int(math.Round(ratio * 100))

	if noColor {
		return strings.Repeat("#", filled) + strings.Repeat("-", meterBarCells-filled) + fmt.Sprintf(" %d%%", pct)
	}
	return strings.Repeat("\u2588", filled) + strings.Repeat("\u2591", meterBarCells-filled) + fmt.Sprintf(" %d%%", pct)
}

func styleMeterBarCell(paddedCell string, styles RenderStyles) string {
	if !strings.ContainsRune(paddedCell, '\u2588') && !strings.ContainsRune(paddedCell, '\u2591') {
		return styles.Value.Render(paddedCell)
	}

	var b strings.Builder
	runes := []rune(paddedCell)
	for i := 0; i < len(runes); {
		r := runes[i]
		j := i + 1
		for j < len(runes) && runes[j] == r {
			j++
		}
		segment := string(runes[i:j])
		switch r {
		case '\u2588':
			b.WriteString(styles.StatusSuccess.Render(segment))
		case '\u2591':
			b.WriteString(styles.Separator.Render(segment))
		default:
			b.WriteString(styles.Value.Render(segment))
		}
		i = j
	}
	return b.String()
}

func formatDurationText(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return raw
	}
	d, ok := parseFlexibleDuration(trimmed)
	if !ok {
		return raw
	}
	return humanizeDuration(d)
}

func parseFlexibleDuration(s string) (time.Duration, bool) {
	if d, err := time.ParseDuration(s); err == nil {
		return d, true
	}
	if d, ok := parseISO8601Duration(s); ok {
		return d, true
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
		sec := f * float64(time.Second)
		if sec > float64(math.MinInt64) && sec < float64(math.MaxInt64) {
			return time.Duration(math.Round(sec)), true
		}
	}
	return 0, false
}

func parseISO8601Duration(s string) (time.Duration, bool) {
	upper := strings.ToUpper(strings.TrimSpace(s))
	negative := false
	if strings.HasPrefix(upper, "-") {
		negative = true
		upper = upper[1:]
	}
	if !strings.HasPrefix(upper, "P") || len(upper) < 3 {
		return 0, false
	}
	rest := upper[1:]
	inTime := false
	numStart := -1
	var total time.Duration
	parsedAny := false

	for i := 0; i < len(rest); i++ {
		ch := rest[i]
		if ch == 'T' {
			if inTime || numStart != -1 {
				return 0, false
			}
			inTime = true
			continue
		}
		if (ch >= '0' && ch <= '9') || ch == '.' {
			if numStart == -1 {
				numStart = i
			}
			continue
		}
		if numStart == -1 {
			return 0, false
		}
		val, err := strconv.ParseFloat(rest[numStart:i], 64)
		if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
			return 0, false
		}
		numStart = -1

		var unit time.Duration
		switch ch {
		case 'D':
			if inTime {
				return 0, false
			}
			unit = 24 * time.Hour
		case 'H':
			if !inTime {
				return 0, false
			}
			unit = time.Hour
		case 'M':
			if !inTime {
				return 0, false
			}
			unit = time.Minute
		case 'S':
			if !inTime {
				return 0, false
			}
			unit = time.Second
		default:
			return 0, false
		}
		prod := math.Round(val * float64(unit))
		if math.IsNaN(prod) || math.IsInf(prod, 0) || prod < 0 || prod >= float64(math.MaxInt64) || float64(total)+prod >= float64(math.MaxInt64) {
			return 0, false
		}
		total += time.Duration(prod)
		parsedAny = true
	}
	if !parsedAny || numStart != -1 {
		return 0, false
	}
	if negative {
		return -total, true
	}
	return total, true
}

func humanizeDuration(d time.Duration) string {
	if d == 0 {
		return "0s"
	}
	sign := ""
	if d < 0 {
		sign = "-"
		if d == math.MinInt64 {
			d = math.MaxInt64
		} else {
			d = -d
		}
	}
	switch {
	case d < time.Millisecond:
		us := d.Microseconds()
		if us == 0 {
			return sign + "<1us"
		}
		return fmt.Sprintf("%s%dus", sign, us)
	case d < time.Second:
		return fmt.Sprintf("%s%dms", sign, d.Milliseconds())
	case d < time.Minute:
		if d%time.Second == 0 || d >= 10*time.Second {
			return fmt.Sprintf("%s%ds", sign, int(d.Round(time.Second)/time.Second))
		}
		val := fmt.Sprintf("%.1f", d.Seconds())
		val = strings.TrimSuffix(val, ".0")
		return sign + val + "s"
	case d < time.Hour:
		totalSec := int(d.Round(time.Second) / time.Second)
		mins, secs := totalSec/60, totalSec%60
		if secs == 0 {
			return fmt.Sprintf("%s%dm", sign, mins)
		}
		return fmt.Sprintf("%s%dm %ds", sign, mins, secs)
	case d < 24*time.Hour:
		totalMin := int(d.Round(time.Minute) / time.Minute)
		hrs, mins := totalMin/60, totalMin%60
		if mins == 0 {
			return fmt.Sprintf("%s%dh", sign, hrs)
		}
		return fmt.Sprintf("%s%dh %dm", sign, hrs, mins)
	default:
		totalHr := int(d.Round(time.Hour) / time.Hour)
		days, hrs := totalHr/24, totalHr%24
		if hrs == 0 {
			return fmt.Sprintf("%s%dd", sign, days)
		}
		return fmt.Sprintf("%s%dd %dh", sign, days, hrs)
	}
}

var timestampLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02T15:04:05",
	"2006-01-02 15:04:05Z07:00",
	"2006-01-02 15:04:05",
	"2006-01-02",
}

func formatRelativeTimeAt(raw string, now time.Time) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return raw
	}
	var parsed time.Time
	ok := false
	for _, layout := range timestampLayouts {
		if t, err := time.Parse(layout, trimmed); err == nil {
			parsed = t
			ok = true
			break
		}
	}
	if !ok {
		return raw
	}

	diff := now.Sub(parsed)
	if diff < 0 {
		ahead := -diff
		switch {
		case ahead < 5*time.Second:
			return "just now"
		case ahead < time.Minute:
			return fmt.Sprintf("in %ds", int(ahead/time.Second))
		case ahead < time.Hour:
			return fmt.Sprintf("in %dm", int(ahead/time.Minute))
		case ahead < 24*time.Hour:
			return fmt.Sprintf("in %dh", int(ahead/time.Hour))
		case ahead < 30*24*time.Hour:
			return fmt.Sprintf("in %dd", int(ahead/(24*time.Hour)))
		case ahead < 365*24*time.Hour:
			return fmt.Sprintf("in %dmo", int(ahead/(30*24*time.Hour)))
		default:
			return fmt.Sprintf("in %dy", int(ahead/(365*24*time.Hour)))
		}
	}

	switch {
	case diff < 5*time.Second:
		return "just now"
	case diff < time.Minute:
		return fmt.Sprintf("%ds ago", int(diff/time.Second))
	case diff < time.Hour:
		return fmt.Sprintf("%dm ago", int(diff/time.Minute))
	case diff < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(diff/time.Hour))
	case diff < 30*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(diff/(24*time.Hour)))
	case diff < 365*24*time.Hour:
		return fmt.Sprintf("%dmo ago", int(diff/(30*24*time.Hour)))
	default:
		return fmt.Sprintf("%dy ago", int(diff/(365*24*time.Hour)))
	}
}

var byteUnits = [...]struct {
	suffix     string
	tenthScale float64
}{
	{"B", 0.1},
	{"KB", 1e2},
	{"MB", 1e5},
	{"GB", 1e8},
	{"TB", 1e11},
	{"PB", 1e14},
	{"EB", 1e17},
	{"ZB", 1e20},
	{"YB", 1e23},
}

// formatBytesText formats non-negative numeric byte counts using SI base-1000
// units (e.g. "0 B", "932 B", "1.5 KB", "2.5 MB"), returning raw unchanged on
// negative, non-finite, overflowing, or non-numeric inputs.
func formatBytesText(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.HasPrefix(trimmed, "-") || strings.ContainsAny(trimmed, "xXpP_") {
		return raw
	}
	val, err := strconv.ParseFloat(trimmed, 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) || val < 0 {
		return raw
	}
	if roundedBytes := math.Round(val); roundedBytes < 1000 {
		return fmt.Sprintf("%d B", int(roundedBytes))
	}

	idx := 1
	for idx < len(byteUnits)-1 {
		if math.Round(val/byteUnits[idx].tenthScale) < 10000 {
			break
		}
		idx++
	}
	roundedTenths := math.Round(val / byteUnits[idx].tenthScale)
	if roundedTenths >= 100000 {
		return raw
	}
	tenths := int64(roundedTenths)
	return fmt.Sprintf("%d.%d %s", tenths/10, tenths%10, byteUnits[idx].suffix)
}

package main

import (
	"fmt"
	"os"

	"github.com/oakwood-commons/kvx/pkg/diff"
)

type ServiceConfig struct {
	Name     string `json:"name"`
	Replicas int    `json:"replicas"`
	Timeout  string `json:"timeout"`
}

func main() {
	before := map[string]any{
		"environment": "staging",
		"services": []ServiceConfig{
			{Name: "auth", Replicas: 2, Timeout: "10s"},
			{Name: "billing", Replicas: 1, Timeout: "15s"},
		},
	}
	after := map[string]any{
		"environment": "production",
		"services": []ServiceConfig{
			{Name: "gateway", Replicas: 3, Timeout: "5s"},
			{Name: "auth", Replicas: 4, Timeout: "30s"},
			{Name: "billing", Replicas: 1, Timeout: "15s"},
		},
	}

	report := diff.Compare(
		before,
		after,
		diff.WithRefs("staging", "production"),
		diff.WithArrayKey("name"),
		diff.WithGroupTopLevel(true),
	)

	_, _ = fmt.Fprint(os.Stdout, diff.Render(report, diff.RenderOptions{}))
}

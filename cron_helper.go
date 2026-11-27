package main

import (
	"fmt"
	"strings"

	"github.com/robfig/cron/v3"
)

func parseCronExpr(expr string) (cron.Schedule, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return nil, fmt.Errorf("cron expression is empty")
	}

	if strings.HasPrefix(expr, "@") {
		return cron.ParseStandard(expr)
	}

	fields := strings.Fields(expr)

	switch len(fields) {
	case 5:
		parser := cron.NewParser(
			cron.Minute |
				cron.Hour |
				cron.Dom |
				cron.Month |
				cron.Dow |
				cron.Descriptor,
		)
		return parser.Parse(expr)

	case 6:
		parser := cron.NewParser(
			cron.Second |
				cron.Minute |
				cron.Hour |
				cron.Dom |
				cron.Month |
				cron.Dow |
				cron.Descriptor,
		)
		return parser.Parse(expr)

	default:
		return nil, fmt.Errorf("invalid cron expression %q: got %d fields, want 5 or 6", expr, len(fields))
	}
}
package api

import (
	"net/http"
	"strconv"
)

func (s server) reports() {
	s.add("GET", "/admin/stats", 200, s.report)
	s.add("GET", "/admin/reports/api-calls", 200, s.report)
	s.add("GET", "/admin/reports/retrieval", 200, s.report)
	s.add("GET", "/admin/reports/retrieval/slow-queries", 200, s.report)
	s.add("GET", "/admin/reports/retrieval/empty-queries", 200, s.report)
	s.add("GET", "/admin/reports/tokens", 200, s.report)
	s.add("GET", "/admin/reports/index-inventory", 200, s.report)
	s.add("GET", "/admin/reports/resources", 200, s.report)
	s.add("GET", "/admin/reports/storage", 200, s.report)
}
func (s server) report(r *http.Request) (any, error) {
	metric := s.e.Metrics
	ctx := r.Context()
	switch r.URL.Path {
	case "/admin/reports/index-inventory":
		return metric.Inventory(ctx, s.e.ActiveID())
	case "/admin/reports/storage":
		return metric.Storage(ctx, s.e.ActiveID(), s.e.Index.Stats(), s.e.State().Settings.Embed.Dimensions)
	}
	query := r.URL.Query()
	number := func(k string, def int) (int, error) {
		if !query.Has(k) {
			return def, nil
		}
		n, err := strconv.Atoi(query.Get(k))
		if err != nil {
			return 0, validation("int_parsing", "Input should be a valid integer", "query", k)
		}
		return n, nil
	}
	hours, err := number("window_hours", 24)
	if err != nil {
		return nil, err
	}
	hours = min(720, max(1, hours))
	switch r.URL.Path {
	case "/admin/stats":
		return metric.Stats(ctx, hours)
	case "/admin/reports/retrieval/slow-queries", "/admin/reports/retrieval/empty-queries":
		limit, err := number("limit", 50)
		if err != nil {
			return nil, err
		}
		return metric.Details(ctx, hours, min(500, max(1, limit)), r.URL.Path == "/admin/reports/retrieval/empty-queries")
	}
	unit := "hour"
	if query.Has("bucket") {
		unit = query.Get("bucket")
	}
	if unit != "hour" && unit != "day" {
		return nil, &responseError{422, "bucket must be 'hour' or 'day'"}
	}
	switch r.URL.Path {
	case "/admin/reports/api-calls":
		return metric.Calls(ctx, hours, unit)
	case "/admin/reports/retrieval":
		return metric.Retrieval(ctx, hours, unit)
	case "/admin/reports/tokens":
		return metric.Tokens(ctx, hours, unit)
	default:
		return metric.Resources(ctx, hours, unit)
	}
}

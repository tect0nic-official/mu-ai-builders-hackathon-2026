package domain

import (
	"sort"
	"strings"
	"time"
)

// RouteService maps a route prefix to the service that owns it (longest prefix wins).
type RouteService struct{ Prefix, Service string }

// ServiceSpec is one catalog entry. UserPath services are charged to the user budget;
// off-path services (settlement, fx cache, notifications) never are, because a user
// request does not wait on them: their failures are delayed or invisible to the user,
// so they get internal metrics only.
type ServiceSpec struct {
	Name     string
	UserPath bool
	// Objective overrides DefaultObjective when > 0.
	Objective float64
}

// ServiceSLIInput configures the per-service edge SLIs.
type ServiceSLIInput struct {
	Specs        []ServiceSpec
	Routes       []RouteService
	Default      float64
	MeasuredAt   string
	WindowStart  time.Time
	WindowEnd    time.Time
	BudgetWindow time.Duration
	LadderAssume string
	Rules        []ExclusionRule
	Tiers        []LadderTier
	Observations []Observation
}

// Service SLI statuses. no_data is never healthy: silence is not evidence of health (R6).
const (
	StatusNoData       = "no_data"
	StatusOK           = "ok"
	StatusBurning      = "burning"
	StatusPage         = "page"
	StatusInternalOnly = "internal_only"
)

// ServiceSLI is one row of GET /slo/services.
type ServiceSLI struct {
	Service         string     `json:"service"`
	UserPath        bool       `json:"user_path"`
	Status          string     `json:"status"`
	Objective       float64    `json:"objective,omitempty"`
	Requests        int64      `json:"requests"`
	Errors          int64      `json:"errors"`
	SLI             *float64   `json:"sli"`
	ErrorRate       *float64   `json:"error_rate"`
	BurnRate        *float64   `json:"burn_rate"`
	BudgetRemaining *float64   `json:"budget_remaining_fraction"`
	Indicator       *Indicator `json:"indicator,omitempty"`
	Note            string     `json:"note"`
	// Source is "counter" for rows derived from mesh counters (Part II); empty/edge otherwise.
	Source string `json:"source,omitempty"`
}

// ComputeServiceSLIs buckets edge observations by owning service in one pass (route
// mapping first, the row's own service tag as fallback), then runs the R1 indicator
// per user-path service. Off-path rows only feed internal counters.
func ComputeServiceSLIs(in ServiceSLIInput) ([]ServiceSLI, error) {
	routes := append([]RouteService(nil), in.Routes...)
	sort.SliceStable(routes, func(i, j int) bool { return len(routes[i].Prefix) > len(routes[j].Prefix) })
	known := make(map[string]int, len(in.Specs))
	for i, s := range in.Specs {
		known[s.Name] = i
	}
	buckets := make([][]Observation, len(in.Specs))
	for i := range in.Observations {
		o := in.Observations[i]
		svc := o.Service
		for _, r := range routes {
			if strings.HasPrefix(o.Route, r.Prefix) {
				svc = r.Service
				break
			}
		}
		if idx, ok := known[svc]; ok {
			buckets[idx] = append(buckets[idx], o)
		}
	}
	out := make([]ServiceSLI, 0, len(in.Specs))
	for i, sp := range in.Specs {
		row := ServiceSLI{Service: sp.Name, UserPath: sp.UserPath, Status: StatusNoData}
		obs := buckets[i]
		if !sp.UserPath {
			row.Status = StatusInternalOnly
			row.Requests = int64(len(obs))
			for k := range obs {
				if obs[k].Error {
					row.Errors++
				}
			}
			row.Note = "off the user path: internal metrics only, never charged to the user error budget (a user request does not wait on it)"
			out = append(out, row)
			continue
		}
		obj := in.Default
		if sp.Objective > 0 {
			obj = sp.Objective
		}
		row.Objective = obj
		res, err := ComputeSLI(SLIInput{MeasuredAt: in.MeasuredAt, Objective: obj, WindowStart: in.WindowStart, WindowEnd: in.WindowEnd,
			BudgetWindow: in.BudgetWindow, LadderAssume: in.LadderAssume, Rules: in.Rules, Tiers: in.Tiers, Observations: obs})
		if err != nil {
			return nil, err
		}
		ind := res.Indicator
		ind.Service = sp.Name
		row.Requests, row.Errors = ind.UserVisible.Requests, ind.UserVisible.Errors
		if ind.NoData {
			row.Note = "no data is not healthy: no edge observations for this service in the window, so nothing can be claimed about it"
			out = append(out, row)
			continue
		}
		sli, er, burn, rem := 1-ind.UserVisible.ErrorRate, ind.UserVisible.ErrorRate, ind.BurnRate, ind.BudgetRemainingFraction
		row.SLI, row.ErrorRate, row.BurnRate, row.BudgetRemaining, row.Indicator = &sli, &er, &burn, &rem, &ind
		row.Status = StatusOK
		if burn >= 1 {
			row.Status = StatusBurning
		}
		if _, ok := PageFiring(ind.Ladder); ok {
			row.Status = StatusPage
		}
		row.Note = "measured at the edge from user-visible requests"
		out = append(out, row)
	}
	return out, nil
}

package fixture

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

const flapBucketSec = 10

var declaredRange = regexp.MustCompile(`between about ([0-9.]+)% and ([0-9.]+)%`)

// detectFlap derives the flap indicator from the fixture: the error series, the self-healing
// controller's backoff schedule, the log lines of both writers of the changed object, and, when
// the series is flat, the low level the fixture itself states.
func detectFlap(f *Scenario) *domain.Flap {
	var ctx struct {
		Controllers []struct {
			Name     string    `json:"name"`
			SelfHeal bool      `json:"self_heal"`
			Backoff  []float64 `json:"self_heal_backoff_seconds"`
		} `json:"controllers"`
	}
	if len(f.Context) == 0 || json.Unmarshal(f.Context, &ctx) != nil {
		return nil
	}
	in := domain.FlapInput{BucketSec: flapBucketSec}
	for _, c := range ctx.Controllers {
		if c.SelfHeal {
			in.SelfHeal, in.Controller, in.BackoffSec = true, c.Name, c.Backoff
			break
		}
	}
	if !in.SelfHeal {
		return nil
	}
	in.Series = domain.BucketSeries(f.Observations, flapBucketSec, int(f.Window.End.Sub(f.Window.Start).Seconds()))
	for _, c := range f.Corrections {
		if m := declaredRange.FindStringSubmatch(c); m != nil {
			if lo, err := strconv.ParseFloat(m[1], 64); err == nil {
				v := lo / 100
				in.DeclaredLow = &v
			}
		}
	}
	objects := map[string]bool{}
	for _, r := range f.Revisions {
		objects[r.ObjectKind+"/"+r.ObjectName] = true
	}
	seen := map[string]bool{}
	for _, l := range f.Logs {
		var m struct {
			Resource string `json:"resource"`
		}
		if json.Unmarshal([]byte(l.Message), &m) != nil || !objects[m.Resource] || seen[l.Service] {
			continue
		}
		seen[l.Service] = true
		role := "out-of-band change"
		if in.Controller != "" && strings.Contains(l.Service, in.Controller) {
			role = "GitOps self-heal"
		}
		in.Contenders = append(in.Contenders, fmt.Sprintf("%s (%s, %s)", l.Service, role, l.ID))
	}
	return domain.DetectFlap(in)
}

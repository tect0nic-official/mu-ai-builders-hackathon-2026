// Command record-llm runs the LIVE llm adapter over the fixture scenarios and writes
// each guard-accepted model output to fixtures/llm-recordings/ for offline replay.
// Keys are read from the environment (or .env) and are never written anywhere.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/fixture"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/guard"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/replay"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/bootstrap"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/config"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if ok && !strings.HasPrefix(k, "#") && os.Getenv(k) == "" {
			_ = os.Setenv(k, v)
		}
	}
}

func main() {
	scenarios := flag.String("scenarios", "A,B,C,D,E,F,G,H,I,J,K,L,M,N,O,P,Q,R", "comma list; scenarios without a fixture are skipped")
	fixtures := flag.String("fixtures", "../../fixtures/corrected", "fixtures dir")
	out := flag.String("out", "../../fixtures/llm-recordings", "recordings dir")
	service := flag.String("service", "payments-api", "edge service")
	dotenv := flag.String("env", "../../.env", "optional .env (unset variables only)")
	flag.Parse()
	loadDotEnv(*dotenv)
	if os.Getenv("CONFIG_DIR") == "" {
		_ = os.Setenv("CONFIG_DIR", "config")
	}
	env := config.Env{ConfigDir: os.Getenv("CONFIG_DIR"), FixturesDir: *fixtures}
	pol, err := reasoning.LoadPolicy(filepath.Join(env.ConfigDir, "agent.yaml"))
	if err != nil {
		fail(err)
	}
	slo, err := config.LoadSLO(filepath.Join(env.ConfigDir, "slo.yaml"))
	if err != nil {
		fail(err)
	}
	src := fixture.NewSource(env.FixturesDir)
	var rec []replay.Recording
	cur := ""
	cfg := reasoning.ConfigFromEnv(reasoning.Config{Adapter: "llm", Provider: bootstrap.ContextProvider(src, slo.SafetyPolicy()), Policy: pol, Fallback: []string{"rules"}})
	cfg.LLM.Timeout = 30 * time.Second
	cfg.LLM.Record = func(req ports.AttributionRequest, res domain.AttributionResult, raw string) {
		o, rej := guard.Validate(raw, guard.Context{Kind: guard.KindAttribution, KnownEvidence: knownIDs(res), Candidates: len(res.Candidates), Injections: res.Attribution.InjectionFlags}, pol)
		if rej != nil {
			return
		}
		in := replay.InputsOf(cur, res.Attribution)
		rec = append(rec, replay.Recording{Source: replay.SourceRecorded, Key: in.Key(), Inputs: in, Output: replay.Output{
			ChosenCandidateIndex: *o.ChosenCandidateIndex, Narrative: o.Narrative, FailureMode: o.FailureMode, CommitIntent: o.CommitIntent, Unknowns: o.Unknowns, EvidenceIDs: o.EvidenceIDs}})
	}
	ad, err := reasoning.New(cfg)
	if err != nil {
		fail(err)
	}
	ids := strings.Split(*scenarios, ",")
	sort.Strings(ids)
	wrote := 0
	for _, id := range ids {
		id = strings.TrimSpace(id)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		sc, err := src.Scenario(ctx, id)
		if err != nil {
			fmt.Printf("%s: skipped (%v)\n", id, err)
			cancel()
			continue
		}
		var changes []ports.Change
		for _, c := range sc.Changes {
			if !c.At.After(sc.WindowEnd) {
				changes = append(changes, c)
			}
		}
		cur, rec = id, nil
		at, err := ad.Attribute(ctx, ports.AttributionRequest{Incident: domain.Incident{ID: "REC-" + id, Scenario: id, Service: *service}, Changes: changes, Evidence: sc.Evidence})
		cancel()
		if err != nil || len(rec) == 0 {
			fmt.Printf("%s: no live output recorded (adapter=%s) %.200s\n", id, at.ReasoningAdapter, at.Narrative)
			continue
		}
		for _, r := range rec {
			if err := replay.Save(*out, r); err != nil {
				fail(err)
			}
			wrote++
		}
		fmt.Printf("%s: recorded %s\n", id, rec[0].Key)
	}
	fmt.Printf("wrote %d recordings to %s\n", wrote, *out)
}

func knownIDs(res domain.AttributionResult) map[string]bool {
	m := map[string]bool{}
	for _, c := range res.Candidates {
		for _, e := range c.Attribution.Evidence {
			m[e.ID] = true
		}
	}
	return m
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "record-llm:", err)
	os.Exit(1)
}

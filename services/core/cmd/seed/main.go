// Command seed ingests a scenario fixture into Postgres (creates a DETECTED incident + attribute job).
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/app"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/bootstrap"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/config"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/telemetry"
)

func main() {
	scenario := flag.String("scenario", "A", "scenario id (A-H)")
	fixtures := flag.String("fixtures", "", "fixtures dir (default FIXTURES_DIR)")
	flag.Parse()
	env, err := config.Load()
	log := telemetry.NewLogger("seed", "seed")
	if err != nil {
		log.Error("invalid config", "err", err)
		os.Exit(1)
	}
	if *fixtures != "" {
		env.FixturesDir = *fixtures
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	rt, err := bootstrap.Build(ctx, env, "seed", log)
	if err != nil {
		log.Error("bootstrap", "err", err)
		os.Exit(1)
	}
	defer rt.Close()
	key := fmt.Sprintf("seed-%s-%d", *scenario, time.Now().UnixNano())
	res, err := rt.Svc.RunScenario(ctx, app.Actor{Name: "seed", Role: "admin"}, key, *scenario)
	if err != nil {
		log.Error("seed failed", "err", err)
		os.Exit(1)
	}
	fmt.Println(string(res.Body))
}

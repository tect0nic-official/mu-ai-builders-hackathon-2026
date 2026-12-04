package domain

import "context"

// Stop is why a stage ended the chain early (recorded as history event stage_stopped).
type Stop struct{ Stage, Reason string }

// Stage is one typed filter of the pipeline (Pipes and Filters, statement section 19):
// detect, measure SLI, evaluate ladder, blast radius, attribute, plan, safety gate, act/verify.
// A stage may stop the chain by returning a non-nil Stop.
type Stage[I, O any] interface {
	Name() string
	Run(ctx context.Context, in I) (O, *Stop, error)
}

// StageFunc adapts a function to Stage.
type StageFunc[I, O any] struct {
	N string
	F func(context.Context, I) (O, *Stop, error)
}

func (s StageFunc[I, O]) Name() string { return s.N }
func (s StageFunc[I, O]) Run(ctx context.Context, in I) (O, *Stop, error) {
	return s.F(ctx, in)
}

type piped[A, B, C any] struct {
	a Stage[A, B]
	b Stage[B, C]
}

func (p piped[A, B, C]) Name() string { return p.a.Name() + "|" + p.b.Name() }
func (p piped[A, B, C]) Run(ctx context.Context, in A) (C, *Stop, error) {
	var zero C
	mid, stop, err := p.a.Run(ctx, in)
	if err != nil || stop != nil {
		return zero, stop, err
	}
	return p.b.Run(ctx, mid)
}

// Pipe composes two stages; the output type of a is the input type of b.
func Pipe[A, B, C any](a Stage[A, B], b Stage[B, C]) Stage[A, C] { return piped[A, B, C]{a, b} }

// StageNames is the canonical eight-stage chain order.
var StageNames = []string{"detect", "measure_sli", "evaluate_ladder", "blast_radius", "attribute", "plan", "safety_gate", "act_verify"}

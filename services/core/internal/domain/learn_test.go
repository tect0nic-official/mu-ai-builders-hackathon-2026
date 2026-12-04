package domain

import "testing"

func att(kind, name, field, mech, conf string) Attribution {
	return Attribution{ObjectKind: kind, ObjectName: name, Field: field, Confidence: conf,
		Evidence: []Evidence{{ID: "E1"}}, RankedCandidates: []RankedCandidate{{Verdict: "candidate", Mechanism: mech}}}
}

func TestApplyCorrectionIgnoresIDsButNotField(t *testing.T) {
	prior := []CorrectionRecord{{IncidentID: "INC-1", From: att("DestinationRule", "ledger", "maxConnections", "pool", "high")}}
	renamed := att("DestinationRule", "ledger-v2", "maxConnections", "pool", "high")
	if ApplyCorrection(&renamed, prior, "INC-9") == nil || renamed.Confidence != "medium" {
		t.Fatalf("rename should still match: %+v", renamed)
	}
	other := att("DestinationRule", "ledger", "http1MaxPendingRequests", "pool", "high")
	if ApplyCorrection(&other, prior, "INC-9") != nil || other.Confidence != "high" {
		t.Fatal("different field must not apply")
	}
	self := att("DestinationRule", "ledger", "maxConnections", "pool", "high")
	if ApplyCorrection(&self, prior, "INC-1") != nil {
		t.Fatal("own correction must not apply")
	}
}

func TestApplyCorrectionNeverBypassesEvidence(t *testing.T) {
	raise := Attribution{}
	to := att("X", "a", "f", "m", "high")
	prior := []CorrectionRecord{{IncidentID: "INC-1", From: att("X", "a", "f", "m", "low"), To: &to}}
	raise = att("X", "b", "f", "m", "low")
	raise.Evidence = nil
	if ApplyCorrection(&raise, prior, "INC-2") != nil {
		t.Fatal("raise without evidence")
	}
	raise = att("X", "b", "f", "m", "low")
	if ApplyCorrection(&raise, prior, "INC-2") == nil || raise.Confidence != "medium" {
		t.Fatalf("raise with evidence: %+v", raise)
	}
	ins := Attribution{Confidence: "insufficient_evidence"}
	if ApplyCorrection(&ins, prior, "INC-2") != nil || ApplyCorrection(nil, prior, "x") != nil || ApplyCorrection(&raise, nil, "x") != nil {
		t.Fatal("no-history/insufficient must be no-op")
	}
}

func TestCalibrationBrier(t *testing.T) {
	c := ComputeCalibration(nil, nil, map[string]float64{"high": .9})
	if c.Count != 0 || c.Brier != nil {
		t.Fatal("empty")
	}
	a := att("X", "a", "f", "m", "high")
	a.Status = "confirmed"
	b := att("X", "b", "f", "m", "high")
	incs := []Incident{{ID: "1", Attribution: &a}, {ID: "2", Attribution: &b}}
	c = ComputeCalibration(incs, []CorrectionRecord{{IncidentID: "2", From: b}}, map[string]float64{"high": .9})
	if c.Count != 2 || c.Buckets[0].Accuracy != .5 || c.Brier == nil || *c.Brier != .41 {
		t.Fatalf("%+v brier %v", c, c.Brier)
	}
}

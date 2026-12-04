package storetest_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/storetest"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

type fixedClock struct{}

func (fixedClock) Now() time.Time { return fixtureTime }

var fixtureTime = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)

// fill sets every field reachable from v to a non-zero value (reflection), so a field added to the
// domain model later is automatically covered by the round trip.
func fill(v reflect.Value, path string) {
	switch v.Kind() {
	case reflect.String:
		v.SetString("s:" + path)
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(7)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(7)
	case reflect.Float32, reflect.Float64:
		v.SetFloat(0.25)
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fill(v.Elem(), path)
	case reflect.Slice:
		s := reflect.MakeSlice(v.Type(), 1, 1)
		fill(s.Index(0), path+"[0]")
		v.Set(s)
	case reflect.Map:
		m := reflect.MakeMap(v.Type())
		k := reflect.New(v.Type().Key()).Elem()
		fill(k, path+".k")
		e := reflect.New(v.Type().Elem()).Elem()
		fill(e, path+".v")
		m.SetMapIndex(k, e)
		v.Set(m)
	case reflect.Interface:
		v.Set(reflect.ValueOf("any:" + path))
	case reflect.Struct:
		if v.Type() == reflect.TypeOf(time.Time{}) {
			v.Set(reflect.ValueOf(fixtureTime))
			return
		}
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				fill(v.Field(i), path+"."+v.Type().Field(i).Name)
			}
		}
	}
}

// zeroPaths lists exported fields that are still zero after a round trip (i.e. were dropped).
func zeroPaths(v reflect.Value, path string, out *[]string) {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			*out = append(*out, path)
			return
		}
		zeroPaths(v.Elem(), path, out)
	case reflect.Slice:
		if v.Len() == 0 {
			*out = append(*out, path)
			return
		}
		for i := 0; i < v.Len(); i++ {
			zeroPaths(v.Index(i), fmt.Sprintf("%s[%d]", path, i), out)
		}
	case reflect.Map:
		if v.Len() == 0 {
			*out = append(*out, path)
		}
	case reflect.Struct:
		if v.Type() == reflect.TypeOf(time.Time{}) {
			if v.IsZero() {
				*out = append(*out, path)
			}
			return
		}
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				zeroPaths(v.Field(i), path+"."+v.Type().Field(i).Name, out)
			}
		}
	default:
		if v.IsZero() {
			*out = append(*out, path)
		}
	}
}

// TestIncidentRoundTripEveryField saves a fully populated incident and reloads it from each store.
// Observation dedup and symptoms are computed on read (domain.Incident documents them as never
// persisted), so they are the only fields excluded from the comparison.
func TestIncidentRoundTripEveryField(t *testing.T) {
	storetest.ForEach(t, fixedClock{}, func(t *testing.T, st ports.Store) {
		var in domain.Incident
		fill(reflect.ValueOf(&in).Elem(), "Incident")
		in.ID = "INC-RT-1"
		in.Plans[0].IncidentID = in.ID // plans are keyed by their incident
		in.Status = domain.Status("DETECTED")
		in.ObservationsTotal, in.Deduplicated, in.Symptoms = 0, 0, nil
		var pre []string
		zeroPaths(reflect.ValueOf(in), "Incident", &pre)
		for _, p := range pre {
			switch p {
			case "Incident.ObservationsTotal", "Incident.Deduplicated", "Incident.Symptoms":
			default:
				t.Fatalf("fixture left %s zero", p)
			}
		}
		ctx := context.Background()
		if err := st.InTx(ctx, func(tx ports.Tx) error { return tx.SaveIncident(in) }); err != nil {
			t.Fatal(err)
		}
		got, err := st.Incident(ctx, in.ID)
		if err != nil {
			t.Fatal(err)
		}
		var dropped []string
		zeroPaths(reflect.ValueOf(got), "Incident", &dropped)
		for _, p := range dropped {
			switch p {
			case "Incident.ObservationsTotal", "Incident.Deduplicated", "Incident.Symptoms":
			default:
				t.Errorf("store dropped %s", p)
			}
		}
		got.CreatedAt, got.UpdatedAt = got.CreatedAt.UTC(), got.UpdatedAt.UTC() // zone is a driver detail, the instant must match
		a, _ := json.Marshal(in)
		b, _ := json.Marshal(got)
		if string(a) != string(b) {
			n := 0
			for n < len(a) && n < len(b) && a[n] == b[n] {
				n++
			}
			lo := max(n-80, 0)
			t.Errorf("round trip differs at byte %d\n in: ...%s\ngot: ...%s", n, a[lo:min(n+120, len(a))], b[lo:min(n+120, len(b))])
		}
	})
}

func TestLiveScenarioRoundTrip(t *testing.T) {
	for _, kind := range []string{storetest.Mem, storetest.PG} {
		t.Run(kind, func(t *testing.T) {
			st := storetest.New(t, kind, fixedClock{})
			ctx := context.Background()
			var nf *domain.NotFoundError
			if _, err := st.GetLiveScenario(ctx, "Kolapata"); !errors.As(err, &nf) {
				t.Fatalf("absent doc must be NotFound, got %v", err)
			}
			for _, doc := range []string{`{"a":1}`, `{"a":2}`} { // second put proves the upsert
				if err := st.PutLiveScenario(ctx, "Kolapata", []byte(doc)); err != nil {
					t.Fatal(err)
				}
			}
			got, err := st.GetLiveScenario(ctx, "Kolapata")
			if err != nil {
				t.Fatal(err)
			}
			var m map[string]int
			if json.Unmarshal(got, &m) != nil || m["a"] != 2 {
				t.Fatalf("got %s", got)
			}
		})
	}
}

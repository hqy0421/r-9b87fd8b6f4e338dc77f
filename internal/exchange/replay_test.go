package exchange_test

import (
	"testing"

	"relayclock/internal/domain"
	"relayclock/internal/exchange"
	"relayclock/internal/report"
)

func TestCrossingUncertaintyIsNotAnAssignment(t *testing.T) {
	trial := domain.Trial{
		ID: "edges",
		Sources: []domain.Source{
			{ID: "timer", Kind: domain.Timer},
			{ID: "pad", Kind: domain.Pad, RawRadius: 2},
			{ID: "camera", Kind: domain.Video},
		},
		Lanes: []domain.Lane{{ID: "lane", Windows: []domain.Window{{From: 10, To: 20}, {From: 20, To: 30}}}},
		Marks: []domain.Mark{
			{ID: "p0", Source: "pad", Ref: domain.Bounds{}},
			{ID: "p1", Source: "pad", Raw: 40, Ref: domain.Bounds{Lo: 40, Hi: 40}},
			{ID: "c0", Source: "camera", Ref: domain.Bounds{}},
			{ID: "c1", Source: "camera", Raw: 40, Ref: domain.Bounds{Lo: 40, Hi: 40}},
		},
		Signals: []domain.Signal{
			{ID: "start", Source: "timer", Kind: domain.Start},
			{ID: "wall", Source: "pad", Lane: "lane", Kind: domain.Touch, Raw: 19},
			{ID: "departure", Source: "camera", Lane: "lane", Kind: domain.Leave, Raw: 20},
		},
	}
	if err := trial.Validate(); err != nil {
		t.Fatal(err)
	}
	r := report.Assemble(exchange.Build(trial))
	for _, b := range r.Replay.Boundaries {
		if b.Touch.Status != "ambiguous" || len(b.Touch.Candidates) != 1 || b.Touch.Signal != "" {
			t.Fatalf("touch must be a candidate only: %#v", b)
		}
	}
	if r.Replay.Boundaries[0].Leave.Status != "missing" || r.Splits[0].Exchange.Time != nil {
		t.Fatal("leave exactly at the upper edge belongs outside the first window")
	}
}

func TestEntrySwimAttribution(t *testing.T) {
	// Two disjoint but adjacent windows. An entry fully inside the first
	// window uniquely opens leg 2; a wide entry straddling the shared edge is
	// a legal candidate for both legs and must not be promoted for either.
	trial := domain.Trial{
		ID: "entries",
		Sources: []domain.Source{
			{ID: "timer", Kind: domain.Timer},
			{ID: "pad", Kind: domain.Pad},
			{ID: "camera", Kind: domain.Video, RawRadius: 1},
		},
		Lanes: []domain.Lane{{ID: "lane", Windows: []domain.Window{{From: 100, To: 200}, {From: 200, To: 300}}}},
		Marks: []domain.Mark{
			{ID: "p0", Source: "pad", Ref: domain.Bounds{}},
			{ID: "p1", Source: "pad", Raw: 400, Ref: domain.Bounds{Lo: 400, Hi: 400}},
			{ID: "c0", Source: "camera", Ref: domain.Bounds{}},
			{ID: "c1", Source: "camera", Raw: 400, Ref: domain.Bounds{Lo: 400, Hi: 400}},
		},
		Signals: []domain.Signal{
			{ID: "start", Source: "timer", Kind: domain.Start},
			{ID: "touch1", Source: "pad", Lane: "lane", Kind: domain.Touch, Raw: 150},
			{ID: "touch2", Source: "pad", Lane: "lane", Kind: domain.Touch, Raw: 250},
			// Contested: [198,200) meets window 1 while [200,202] meets window 2.
			{ID: "entry-cross", Source: "camera", Lane: "lane", Kind: domain.Entry, Raw: 200},
			// Unique to window 1, fully contained.
			{ID: "entry-sole", Source: "camera", Lane: "lane", Kind: domain.Entry, Raw: 160},
		},
	}
	if err := trial.Validate(); err != nil {
		t.Fatal(err)
	}
	review := report.Assemble(exchange.Build(trial))
	boundaries := review.Replay.Boundaries
	if len(boundaries) != 2 || boundaries[0].Entry == nil {
		t.Fatalf("missing entry pick: %#v", boundaries)
	}
	// Two candidates in window 1, neither fully and solely owned.
	if got := boundaries[0].Entry; got.Status != "ambiguous" || len(got.Candidates) != 2 || got.Signal != "" {
		t.Fatalf("shared-window entry must stay ambiguous: %#v", got)
	}
	// The same wide observation also reaches window 2.
	// entry-cross projects to [198,202]; its upper half intersects window 2.
	var window2Candidates []string
	for _, o := range review.Replay.Observations {
		if o.Signal.Kind == domain.Entry && o.Time != nil &&
			!(o.Time.Hi < 200 || o.Time.Lo >= 300) {
			window2Candidates = append(window2Candidates, o.Signal.ID)
		}
	}
	if len(window2Candidates) != 1 || window2Candidates[0] != "entry-cross" {
		t.Fatalf("straddling entry must remain a candidate for leg 2: %v", window2Candidates)
	}
	leg2 := review.Splits[1]
	if leg2.EntrySwim == nil {
		t.Fatal("leg 2 must carry an entry-swim row even when unresolved")
	}
	if leg2.EntrySwim.Time != nil || leg2.EntrySwim.From.Status != "ambiguous" {
		t.Fatalf("contested entry must leave the run blank: %#v", leg2.EntrySwim)
	}
}

func TestEntrySwimRequiresUniqueEvidence(t *testing.T) {
	// A single, fully-contained entry gives a real bounded entry-swim; the
	// ordinary leave-based swim and the exchange stay untouched.
	trial := domain.Trial{
		ID: "sole",
		Sources: []domain.Source{
			{ID: "timer", Kind: domain.Timer},
			{ID: "pad", Kind: domain.Pad},
			{ID: "camera", Kind: domain.Video},
		},
		Lanes: []domain.Lane{{ID: "lane", Windows: []domain.Window{{From: 100, To: 200}, {From: 200, To: 300}}}},
		Marks: []domain.Mark{
			{ID: "p0", Source: "pad", Ref: domain.Bounds{}},
			{ID: "p1", Source: "pad", Raw: 400, Ref: domain.Bounds{Lo: 400, Hi: 400}},
			{ID: "c0", Source: "camera", Ref: domain.Bounds{}},
			{ID: "c1", Source: "camera", Raw: 400, Ref: domain.Bounds{Lo: 400, Hi: 400}},
		},
		Signals: []domain.Signal{
			{ID: "start", Source: "timer", Kind: domain.Start},
			{ID: "touch1", Source: "pad", Lane: "lane", Kind: domain.Touch, Raw: 150},
			{ID: "leave1", Source: "camera", Lane: "lane", Kind: domain.Leave, Raw: 155},
			{ID: "entry1", Source: "camera", Lane: "lane", Kind: domain.Entry, Raw: 170},
			{ID: "touch2", Source: "pad", Lane: "lane", Kind: domain.Touch, Raw: 260},
		},
	}
	if err := trial.Validate(); err != nil {
		t.Fatal(err)
	}
	review := report.Assemble(exchange.Build(trial))
	leg1, leg2 := review.Splits[0], review.Splits[1]
	if leg1.EntrySwim != nil {
		t.Fatal("the first leg has no preceding entry and must not have an entry-swim")
	}
	if leg2.EntrySwim == nil || leg2.EntrySwim.From.Signal != "entry1" || leg2.EntrySwim.Time == nil {
		t.Fatalf("unique entry must produce a bounded run: %#v", leg2.EntrySwim)
	}
	if want := (domain.Bounds{Lo: 90, Hi: 90}); *leg2.EntrySwim.Time != want {
		t.Fatalf("entry-swim = %v, want %v", *leg2.EntrySwim.Time, want)
	}
	if leg1.Exchange == nil || leg1.Exchange.Time == nil ||
		leg1.Exchange.From.Signal != "touch1" || leg1.Exchange.To.Signal != "leave1" {
		t.Fatalf("touch-to-leave exchange must remain as before: %#v", leg1.Exchange)
	}
	if leg2.Swim.From.Signal != "leave1" {
		t.Fatal("the ordinary leave-based swim must keep the leave as its start")
	}
}

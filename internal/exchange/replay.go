package exchange

import (
	"sort"

	"relayclock/internal/clock"
	"relayclock/internal/domain"
)

type Pick struct {
	Status     string   `json:"status"`
	Signal     string   `json:"signal,omitempty"`
	Candidates []string `json:"candidates,omitempty"`
}

type Boundary struct {
	Lane   string        `json:"lane"`
	Leg    int           `json:"leg"`
	Window domain.Window `json:"window"`
	Touch  Pick          `json:"touch"`
	// Entry is the water-entry observation that opens the following leg.
	// Entries are picked against this leg's window, so an observation whose
	// interval also reaches the neighbouring window stays ambiguous and can
	// never be treated as the definite start of both legs.
	Entry *Pick `json:"entry,omitempty"`
	Leave *Pick `json:"leave,omitempty"`
}

type Replay struct {
	Trial        string              `json:"trial"`
	Revision     uint64              `json:"revision"`
	Observations []clock.Observation `json:"observations"`
	Start        Pick                `json:"start"`
	Boundaries   []Boundary          `json:"boundaries"`
}

func Build(t domain.Trial) Replay {
	r := Replay{
		Trial: t.ID, Revision: t.Revision,
		Observations: make([]clock.Observation, 0, len(t.Signals)),
	}
	mapper := clock.New(t)
	for _, signal := range t.Signals {
		r.Observations = append(r.Observations, mapper.Project(signal))
	}
	sort.Slice(r.Observations, func(i, j int) bool {
		return r.Observations[i].Signal.ID < r.Observations[j].Signal.ID
	})
	var starts []clock.Observation
	byLane := make(map[string][]clock.Observation)
	for _, o := range r.Observations {
		if o.Signal.Kind == domain.Start && o.Time != nil {
			starts = append(starts, o)
		} else if o.Time != nil {
			byLane[o.Signal.Lane] = append(byLane[o.Signal.Lane], o)
		}
	}
	r.Start = pick(starts, nil)
	for _, lane := range t.Lanes {
		observations := byLane[lane.ID]
		for i, w := range lane.Windows {
			touches, leaves := candidates(observations, w)
			entries := entryCandidates(observations, w)
			b := Boundary{Lane: lane.ID, Leg: i + 1, Window: w, Touch: pick(touches, &w)}
			// An entry observed around leg i's wall belongs to the swimmer of
			// leg i+1. Only a unique, fully contained pick is promoted; an
			// entry shared with a neighbouring window stays ambiguous.
			if i < len(lane.Windows)-1 {
				entry := pick(entries, &w)
				b.Entry = &entry
			}
			if i < len(lane.Windows)-1 {
				outgoing := pick(leaves, &w)
				b.Leave = &outgoing
			}
			r.Boundaries = append(r.Boundaries, b)
		}
	}
	return r
}

func candidates(observations []clock.Observation, window domain.Window) (touches, leaves []clock.Observation) {
	for _, o := range observations {
		// An observation interval is closed; a planning window is half-open.
		if o.Time.Hi < window.From || o.Time.Lo >= window.To {
			continue
		}
		if o.Signal.Kind == domain.Touch {
			touches = append(touches, o)
		} else if o.Signal.Kind == domain.Leave {
			leaves = append(leaves, o)
		}
	}
	return touches, leaves
}

// entryCandidates keeps the closed-interval vs half-open-window rule used for
// touches and leaves, so an entry straddling two adjacent windows remains a
// candidate in both and cannot be assigned as a definite start to either leg.
func entryCandidates(observations []clock.Observation, window domain.Window) []clock.Observation {
	var entries []clock.Observation
	for _, o := range observations {
		if o.Signal.Kind != domain.Entry {
			continue
		}
		if o.Time.Hi < window.From || o.Time.Lo >= window.To {
			continue
		}
		entries = append(entries, o)
	}
	return entries
}

func pick(observations []clock.Observation, window *domain.Window) Pick {
	if len(observations) == 0 {
		return Pick{Status: "missing"}
	}
	p := Pick{Status: "ambiguous"}
	for _, o := range observations {
		p.Candidates = append(p.Candidates, o.Signal.ID)
	}
	if len(observations) == 1 {
		only := observations[0]
		if window == nil || (only.Time.Lo >= window.From && only.Time.Hi < window.To) {
			p.Status = "observed"
			p.Signal = only.Signal.ID
		}
	}
	return p
}

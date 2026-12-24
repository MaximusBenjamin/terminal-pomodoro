package api

import (
	"slices"
	"time"
)

// The rules for sessions as arithmetic. A session occupies the time from its
// start to its start plus its length.

const (
	longestSpan = 2 * 60 * 60 // seconds
	shortPiece  = 10          // seconds; less than this is not kept
)

// Span is the time one session occupies.
type Span struct {
	ID, HabitID int
	Name        string
	Start       time.Time
	Seconds     int
}

// End is the moment the span is over.
func (s Span) End() time.Time {
	return s.Start.Add(time.Duration(s.Seconds) * time.Second)
}

// shared is the time a and b have in common; zero or less when they have none.
func shared(a, b Span) time.Duration {
	from, to := a.Start, a.End()
	if b.Start.After(from) {
		from = b.Start
	}
	if end := b.End(); end.Before(to) {
		to = end
	}
	return to.Sub(from)
}

// Overlaps reports whether two sessions of one person count as overlapping:
// they share more than 60 seconds, or more than half of the shorter one if
// that is less.
func Overlaps(a, b Span) bool {
	half := time.Duration(min(a.Seconds, b.Seconds)) * time.Second / 2
	return shared(a, b) > min(time.Minute, half)
}

// Cut takes from s the time that others already occupy. When none of them
// overlaps s, pieces is s itself. Otherwise all time shared with any of them
// is taken away, and what is left comes in whole seconds, without pieces under
// 10 seconds. clashes are those that overlap s, by start.
func Cut(s Span, others []Span) (pieces, clashes []Span) {
	others = slices.Clone(others)
	slices.SortStableFunc(others, func(a, b Span) int { return a.Start.Compare(b.Start) })
	for _, o := range others {
		if Overlaps(s, o) {
			clashes = append(clashes, o)
		}
	}
	if clashes == nil {
		return []Span{s}, nil
	}
	from := s.Start
	keep := func(to time.Time) {
		start := from.Add(time.Second - 1).Truncate(time.Second)
		if n := int(to.Truncate(time.Second).Sub(start) / time.Second); n >= shortPiece {
			p := s
			p.Start, p.Seconds = start, n
			pieces = append(pieces, p)
		}
	}
	for _, o := range others {
		if shared(s, o) <= 0 {
			continue
		}
		keep(o.Start)
		if o.End().After(from) {
			from = o.End()
		}
	}
	keep(s.End())
	return pieces, clashes
}

// CutLong cuts s into back-to-back pieces of at most 2 hours. A rest under 10
// seconds is dropped.
func CutLong(s Span) []Span {
	var pieces []Span
	for s.Seconds > longestSpan {
		p := s
		p.Seconds = longestSpan
		pieces = append(pieces, p)
		s.Start, s.Seconds = p.End(), s.Seconds-longestSpan
	}
	if pieces == nil || s.Seconds >= shortPiece {
		pieces = append(pieces, s)
	}
	return pieces
}

// Pieces makes a session of each piece cut from n. Overtime was the last part
// of n, so each gets the seconds of it that fall inside.
func Pieces(n NewSession, spans []Span) []NewSession {
	whole := Span{Start: n.Start, Seconds: n.ActualSeconds}
	over := Span{Start: whole.End().Add(-time.Duration(n.OvertimeSeconds) * time.Second), Seconds: n.OvertimeSeconds}
	out := make([]NewSession, 0, len(spans))
	for _, s := range spans {
		p := n
		p.Start, p.ActualSeconds = s.Start, s.Seconds
		p.OvertimeSeconds = max(int(shared(s, over)/time.Second), 0)
		out = append(out, p)
	}
	return out
}

// FreeSpot finds room for a session of which no time was typed. First the
// place that ends at latestEnd, even if it starts before from; then the
// nearest free place before it that starts at from or later; then the nearest
// one after it that ends at until or earlier. Free means no time shared with
// any of others.
func FreeSpot(seconds int, latestEnd, from, until time.Time, others []Span) (start time.Time, ok bool) {
	length := time.Duration(seconds) * time.Second
	free := func(t time.Time) bool {
		place := Span{Start: t, Seconds: seconds}
		return !slices.ContainsFunc(others, func(o Span) bool { return shared(place, o) > 0 })
	}
	first := latestEnd.Add(-length)
	if free(first) {
		return first, true
	}
	// An earlier place ends where another session starts.
	for _, o := range others {
		t := o.Start.Add(-length)
		if t.Before(first) && !t.Before(from) && free(t) && (!ok || t.After(start)) {
			start, ok = t, true
		}
	}
	if ok {
		return start, true
	}
	// A later one starts where another session ends, or at from.
	later := []time.Time{from}
	for _, o := range others {
		later = append(later, o.End())
	}
	slices.SortFunc(later, time.Time.Compare)
	for _, t := range later {
		if t.After(first) && !t.Before(from) && !t.Add(length).After(until) && free(t) {
			return t, true
		}
	}
	return time.Time{}, false
}

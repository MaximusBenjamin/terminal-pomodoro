package api

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"
)

// at is a time on one made-up day in the past, given as "15:04:05".
func at(clock string) time.Time {
	t, err := time.Parse("2006-01-02 15:04:05", "2025-03-04 "+clock)
	if err != nil {
		panic(err)
	}
	return t
}

func span(from, to string) Span {
	return Span{Start: at(from), Seconds: int(at(to).Sub(at(from)) / time.Second)}
}

func TestB46Cut(t *testing.T) {
	a := Span{ID: 1, HabitID: 2, Name: "Maths", Start: at("10:00:00"), Seconds: 3600}
	part := func(from, to string) Span {
		p := a
		p.Start, p.Seconds = at(from), span(from, to).Seconds
		return p
	}
	for _, c := range []struct {
		name            string
		others          []Span
		pieces, clashes []Span // clashes nil: the session stays as it is
	}{
		{"back to back", []Span{span("11:00:00", "12:00:00"), span("09:00:00", "10:00:00")}, []Span{a}, nil},
		{"60 s shared", []Span{span("09:30:00", "10:01:00")}, []Span{a}, nil},
		{"61 s shared", []Span{span("09:30:00", "10:01:01")},
			[]Span{part("10:01:01", "11:00:00")}, []Span{span("09:30:00", "10:01:01")}},
		{"inside", []Span{span("10:20:00", "10:40:00")},
			[]Span{part("10:00:00", "10:20:00"), part("10:40:00", "11:00:00")}, []Span{span("10:20:00", "10:40:00")}},
		{"covered by two", []Span{span("10:00:00", "11:00:00"), span("09:00:00", "12:00:00")},
			nil, []Span{span("09:00:00", "12:00:00"), span("10:00:00", "11:00:00")}},
		{"40 s inside", []Span{span("10:30:00", "10:30:40")},
			[]Span{part("10:00:00", "10:30:00"), part("10:30:40", "11:00:00")}, []Span{span("10:30:00", "10:30:40")}},
		{"a small share goes too", []Span{span("09:30:00", "10:00:40"), span("10:50:00", "11:30:00")},
			[]Span{part("10:00:40", "10:50:00")}, []Span{span("10:50:00", "11:30:00")}},
		{"5 s left", []Span{span("09:00:00", "10:59:55")}, nil, []Span{span("09:00:00", "10:59:55")}},
		{"10 s left", []Span{span("09:00:00", "10:59:50")},
			[]Span{part("10:59:50", "11:00:00")}, []Span{span("09:00:00", "10:59:50")}},
	} {
		pieces, clashes := Cut(a, c.others)
		if !reflect.DeepEqual(pieces, c.pieces) || !reflect.DeepEqual(clashes, c.clashes) {
			t.Errorf("%s: pieces %v, clashes %v; want %v, %v", c.name, pieces, clashes, c.pieces, c.clashes)
		}
		for _, o := range c.others {
			want := slices.ContainsFunc(c.clashes, func(x Span) bool { return x == o })
			if Overlaps(a, o) != want || Overlaps(o, a) != want {
				t.Errorf("%s: Overlaps with %v = %v, want %v", c.name, o, !want, want)
			}
		}
	}
}

func TestB46WholeSeconds(t *testing.T) {
	s := Span{Start: at("10:00:00").Add(300 * time.Millisecond), Seconds: 3600}
	o := Span{Start: at("10:20:00").Add(700 * time.Millisecond), Seconds: 600}
	got, _ := Cut(s, []Span{o})
	want := []Span{span("10:00:01", "10:20:00"), span("10:30:01", "11:00:00")}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func lengths(spans []Span) (out []int) {
	for _, s := range spans {
		out = append(out, s.Seconds)
	}
	return out
}

func TestB46CutLong(t *testing.T) {
	for _, c := range []struct {
		seconds int
		want    []int
	}{
		{5, []int{5}},
		{7200, []int{7200}},
		{7205, []int{7200}},
		{7210, []int{7200, 10}},
		{3 * 3600, []int{7200, 3600}},
		{5 * 3600, []int{7200, 7200, 3600}},
	} {
		got := CutLong(Span{Start: at("10:00:00"), Seconds: c.seconds})
		if !slices.Equal(lengths(got), c.want) {
			t.Errorf("%d s: got %v, want %v", c.seconds, lengths(got), c.want)
		}
		for i := 1; i < len(got); i++ {
			if !got[i].Start.Equal(got[i-1].End()) {
				t.Errorf("%d s: piece %d does not follow the one before", c.seconds, i)
			}
		}
	}
}

func TestB46Overtime(t *testing.T) {
	n := NewSession{HabitID: 3, PlannedMinutes: 40, ActualSeconds: 3600, OvertimeSeconds: 1200, Completed: true, Start: at("10:00:00")}
	pieces, _ := Cut(Span{Start: n.Start, Seconds: n.ActualSeconds}, []Span{span("10:20:00", "10:40:00")})
	want := []NewSession{
		{HabitID: 3, PlannedMinutes: 40, ActualSeconds: 1200, OvertimeSeconds: 0, Completed: true, Start: at("10:00:00")},
		{HabitID: 3, PlannedMinutes: 40, ActualSeconds: 1200, OvertimeSeconds: 1200, Completed: true, Start: at("10:40:00")},
	}
	if got := Pieces(n, pieces); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestB46FreeSpot(t *testing.T) {
	end, four := at("15:00:00"), at("04:00:00")
	nextFour := four.Add(24 * time.Hour)
	for _, c := range []struct {
		name  string
		until time.Time
		taken []Span
		want  string // "": no room
	}{
		{"free", end, nil, "14:30:00"},
		{"back to back with the next", end, []Span{span("15:00:00", "16:00:00")}, "14:30:00"},
		{"taken at the end", end, []Span{span("14:40:00", "15:00:00")}, "14:10:00"},
		{"even a few seconds", end, []Span{span("14:59:40", "15:00:00")}, "14:29:40"},
		{"full today", end, []Span{span("04:00:00", "15:00:00")}, ""},
		{"full until then, another day", nextFour, []Span{span("04:00:00", "15:00:00")}, "15:00:00"},
	} {
		got, ok := FreeSpot(1800, end, four, c.until, c.taken)
		if ok != (c.want != "") || ok && !got.Equal(at(c.want)) {
			t.Errorf("%s: got %v %v, want %q", c.name, got.Format("15:04:05"), ok, c.want)
		}
	}
	// The first place may start before from, as today; no other one may.
	if got, ok := FreeSpot(1800, at("04:10:00"), four, at("04:10:00"), nil); !ok || !got.Equal(at("03:40:00")) {
		t.Errorf("just after four: got %v %v", got, ok)
	}
	if got, ok := FreeSpot(1800, at("04:10:00"), four, at("04:10:00"), []Span{span("04:00:00", "04:05:00")}); ok {
		t.Errorf("before from: got %v, want no room", got)
	}
}

const generated = 100_000

// Every second of the session that lies wholly inside it and touches no other
// session is free. Cut must return exactly the runs of 10 or more of them.
func TestB46GeneratedCut(t *testing.T) {
	r := rand.New(rand.NewPCG(46, 1))
	base := at("10:00:00")
	random := func() Span {
		// Half of the cases on whole seconds, half with fractions.
		start := base.Add(time.Duration(r.IntN(900)) * time.Second)
		if r.IntN(2) == 0 {
			start = start.Add(time.Duration(r.IntN(1000)) * time.Millisecond)
		}
		n := 1 + r.IntN(400)
		if r.IntN(4) == 0 {
			n = 1 + r.IntN(20)
		}
		return Span{ID: r.IntN(1000), Start: start, Seconds: n}
	}
	touches := func(from, to time.Time, o Span) bool { return o.Start.Before(to) && from.Before(o.End()) }
	for i := range generated {
		s := random()
		others := make([]Span, r.IntN(5))
		var clashing int
		for j := range others {
			others[j] = random()
			o := others[j]
			shared := min(s.End().Sub(base), o.End().Sub(base)) - max(s.Start.Sub(base), o.Start.Sub(base))
			want := shared > min(time.Minute, time.Duration(s.Seconds)*time.Second/2, time.Duration(o.Seconds)*time.Second/2)
			if Overlaps(s, o) != want {
				t.Fatalf("case %d: Overlaps(%v, %v) = %v", i, s, o, !want)
			}
			if want {
				clashing++
			}
		}
		pieces, clashes := Cut(s, others)
		if len(clashes) != clashing || !slices.IsSortedFunc(clashes, func(a, b Span) int { return a.Start.Compare(b.Start) }) {
			t.Fatalf("case %d: s %v others %v: clashes %v", i, s, others, clashes)
		}
		if clashing == 0 {
			if len(pieces) != 1 || pieces[0] != s {
				t.Fatalf("case %d: s %v changed to %v", i, s, pieces)
			}
			continue
		}
		var want []Span
		run := 0
		for sec := base; !sec.After(s.End()); sec = sec.Add(time.Second) {
			next := sec.Add(time.Second)
			free := !sec.Before(s.Start) && !next.After(s.End()) &&
				!slices.ContainsFunc(others, func(o Span) bool { return touches(sec, next, o) })
			if free {
				run++
				continue
			}
			if run >= 10 {
				want = append(want, Span{ID: s.ID, Start: sec.Add(-time.Duration(run) * time.Second), Seconds: run})
			}
			run = 0
		}
		if !reflect.DeepEqual(pieces, want) {
			t.Fatalf("case %d: s %v others %v: pieces %v, want %v", i, s, others, pieces, want)
		}
	}
}

func TestB46GeneratedCutLongAndPieces(t *testing.T) {
	r := rand.New(rand.NewPCG(46, 2))
	for i := range generated {
		n := NewSession{HabitID: 1, PlannedMinutes: 25, ActualSeconds: 1 + r.IntN(60_000), Completed: r.IntN(2) == 0,
			Start: at("00:00:00").Add(time.Duration(r.IntN(1000)) * time.Millisecond)}
		n.OvertimeSeconds = r.IntN(n.ActualSeconds + 1)
		spans := CutLong(Span{Start: n.Start, Seconds: n.ActualSeconds})
		sessions := Pieces(n, spans)
		if len(sessions) != len(spans) {
			t.Fatalf("case %d: %d sessions from %d pieces", i, len(sessions), len(spans))
		}
		start, total, overtime := n.Start, 0, 0
		for _, p := range sessions {
			if !p.Start.Equal(start) || p.ActualSeconds > 7200 || p.OvertimeSeconds < 0 || p.OvertimeSeconds > p.ActualSeconds {
				t.Fatalf("case %d: %+v gave %+v", i, n, sessions)
			}
			start = start.Add(time.Duration(p.ActualSeconds) * time.Second)
			total += p.ActualSeconds
			overtime += p.OvertimeSeconds
		}
		dropped := n.ActualSeconds - total
		if dropped < 0 || dropped >= 10 || overtime != max(n.OvertimeSeconds-dropped, 0) {
			t.Fatalf("case %d: %+v gave %+v", i, n, sessions)
		}
	}
}

// All times lie on a grid of 5 minutes, so trying every grid point finds the
// nearest free place.
func TestB46GeneratedFreeSpot(t *testing.T) {
	r := rand.New(rand.NewPCG(46, 3))
	const step = 5 * time.Minute
	base := at("00:00:00")
	point := func(n int) time.Time { return base.Add(time.Duration(n) * step) }
	for i := range generated {
		size, end, from := 1+r.IntN(24), 30+r.IntN(60), 20+r.IntN(40)
		until := end
		if r.IntN(2) == 0 {
			until = end + r.IntN(40)
		}
		others := make([]Span, r.IntN(8))
		for j := range others {
			others[j] = Span{Start: point(r.IntN(130)), Seconds: (1 + r.IntN(24)) * int(step/time.Second)}
		}
		free := func(start int) bool {
			return !slices.ContainsFunc(others, func(o Span) bool {
				return o.Start.Before(point(start+size)) && point(start).Before(o.End())
			})
		}
		want, found := end-size, free(end-size)
		for p := end - size - 1; !found && p >= from; p-- {
			want, found = p, free(p)
		}
		for p := max(end-size+1, from); !found && p+size <= until; p++ {
			want, found = p, free(p)
		}
		got, ok := FreeSpot(size*int(step/time.Second), point(end), point(from), point(until), others)
		if ok != found || ok && !got.Equal(point(want)) {
			t.Fatalf("case %d: size %d end %d from %d until %d others %v: got %v %v, want %d %v",
				i, size, end, from, until, others, got.Sub(base)/step, ok, want, found)
		}
	}
}

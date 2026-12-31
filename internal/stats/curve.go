package stats

import "math"

// curve runs through every value and never rises above or dips below its
// neighbours (monotone cubic).
func curve(v []float64, t float64) float64 {
	slope := func(i int) float64 {
		if i == 0 || i == len(v)-1 {
			return 0
		}
		a, b := v[i]-v[i-1], v[i+1]-v[i]
		if a*b <= 0 {
			return 0
		}
		return 2 * a * b / (a + b)
	}
	i := min(len(v)-2, int(t))
	t -= float64(i)
	u := 1 - t
	return v[i]*(1+2*t)*u*u + slope(i)*t*u*u + v[i+1]*t*t*(3-2*t) - slope(i+1)*t*t*u
}

const subW, subH = 8, 16

type block struct {
	r  rune
	in func(x, y int) bool
	// level: as wide as the cell. The others leave marks if drawn from the font.
	level bool
}

var blocks = func() (out []block) {
	for i, r := range []rune("▁▂▃▄▅▆▇") {
		out = append(out, block{r, func(_, y int) bool { return y >= subH-2*(i+1) }, true})
	}
	for i, r := range []rune("▎▍▌▋▊") {
		out = append(out, block{r, func(x, _ int) bool { return x <= i+1 }, false})
	}
	return append(out, block{'▀', func(_, y int) bool { return y < subH/2 }, true}, block{'▐', func(x, _ int) bool { return x >= subW/2 }, false})
}()

// stack draws series on top of each other over the whole of b.
func (c *canvas) stack(b box, series [][]float64, cols []rgb, empty rgb) {
	if len(series) == 0 {
		return
	}
	top := 0.0
	for i := range series[0] {
		sum := 0.0
		for _, s := range series {
			sum += s[i]
		}
		top = max(top, sum)
	}
	if top == 0 {
		top = 1
	}
	edges := make([][]float64, b.w*subW)
	for x := range edges {
		t := (float64(x) + .5) / float64(len(edges)) * float64(len(series[0])-1)
		sum := 0.0
		for _, s := range series {
			sum += curve(s, t)
			edges[x] = append(edges[x], sum/top*float64(b.h*subH))
		}
	}
	c.paint(b, edges, cols, empty)
}

// bars draws one bar per day, wide columns from each of at, its parts on top
// of each other.
func (c *canvas) bars(b box, days [][]float64, at []int, wide int, top float64, cols []rgb, empty rgb) {
	edges := make([][]float64, b.w*subW)
	for i, parts := range days {
		for x := at[i] * subW; x < (at[i]+wide)*subW; x++ {
			sum := 0.0
			for _, h := range parts {
				sum += h
				e := math.Round(sum/top*float64(b.h*subH)/2) * 2
				if sum > 0 {
					e = max(2, e)
				}
				edges[x] = append(edges[x], e)
			}
		}
	}
	c.paint(b, edges, cols, empty)
}

// paint fills b with layers up to the heights in edges. Each cell gets the
// block and the two colours that match the exact shape best.
func (c *canvas) paint(b box, edges [][]float64, cols []rgb, empty rgb) {
	at := func(x, y int) int {
		up := float64(b.h*subH-y) - .5
		for i, e := range edges[x] {
			if up < e {
				return i
			}
		}
		return len(cols)
	}
	colour := func(i int) rgb {
		if i == len(cols) {
			return empty
		}
		return cols[i]
	}
	most := func(n []int) (best int) {
		for i := range n {
			if n[i] > n[best] {
				best = i
			}
		}
		return best
	}
	for cy := 0; cy < b.h; cy++ {
		for cx := 0; cx < b.w; cx++ {
			var pts [subW][subH]int
			all := make([]int, len(cols)+1)
			for x := range pts {
				for y := range pts[x] {
					pts[x][y] = at(cx*subW+x, cy*subH+y)
					all[pts[x][y]]++
				}
			}
			whole := most(all)
			r, fg, bg, right := '█', whole, whole, all[whole]
			for _, k := range blocks {
				if right == subW*subH {
					break
				}
				in, out := make([]int, len(all)), make([]int, len(all))
				for x := range pts {
					for y, l := range pts[x] {
						if k.in(x, y) {
							in[l]++
						} else {
							out[l]++
						}
					}
				}
				f, g := most(in), most(out)
				if c.flat && f == len(cols) || c.fullEdges && !k.level {
					continue
				}
				if n := in[f] + out[g]; n > right {
					r, fg, bg, right = k.r, f, g, n
				}
			}
			if fg == bg && c.mono && fg < len(cols) {
				r = []rune("█▓▒░▚▞")[fg%6]
			}
			if fg == len(cols) && fg == bg {
				continue
			}
			if fg == bg && !c.flat {
				c.fill(b.x+cx, b.y+cy, 1, colour(fg))
				continue
			}
			c.set(b.x+cx, b.y+cy, r, colour(fg), false)
			if bg < len(cols) {
				col := colour(bg)
				c.cells[(b.y+cy)*c.w+b.x+cx].bg = &col
			}
		}
	}
}

package stats

import "github.com/charmbracelet/x/ansi"

// smoothGlyphs are the largest digits and their units, drawn with slanted
// characters.
var smoothGlyphs = map[rune][4]string{
	'0': {"🭄🬝🬎🬎🬎🬬🭏", "█▌   ▐█", "█▌   ▐█", "🭕🬺🬹🬹🬹🬻🭠"},
	'1': {"🭆🭂█▌ ", "🭘 █▌ ", "  █▌ ", "🬦🬹█🬺🬹"},
	'2': {"🭄🬝🬎🬎🬎🬬🭏", "   🭈🭆🭁🭞", "🭈🭆🭂🭞🭜🭘 ", "███🭍🬹🬹🬹"},
	'3': {"🭄🬝🬎🬎🬎🬬🭏", "  🬞🬭🬭🬷█", "  🬁🬂🬂🬨█", "🭕🬺🬹🬹🬹🬻🭠"},
	'4': {"  🭊🭁█▌ ", "🭇🭄🭝🭚█▌ ", "🭁█🬺🬹█🬺🬹", "    █▌ "},
	'5': {"█🬝🬎🬎🬎🬎🬄", "█🬲🬭🬭🬭🬭🬽", "🬂🬂🬂🬂🬂🬨█", "🭕🬺🬹🬹🬹🬻🭠"},
	'6': {"🭄🬝🬎🬎🬎🬬🭏", "█🬲🬭🬭🬭🬭🬽", "█🬕🬂🬂🬂🬨█", "🭕🬺🬹🬹🬹🬻🭠"},
	'7': {"🬎🬎🬎🬎🬎██", "    🭋█🭡", "    🭅█🭛", "   🭋█🭡 "},
	'8': {"🭄🬝🬎🬎🬎🬬🭏", "█🬲🬭🬭🬭🬷█", "█🬕🬂🬂🬂🬨█", "🭕🬺🬹🬹🬹🬻🭠"},
	'9': {"🭄🬝🬎🬎🬎🬬🭏", "█🬲🬭🬭🬭🬷█", "🭣🬂🬂🬂🬂🬨█", "🭕🬺🬹🬹🬹🬻🭠"},
	'h': {"     ", "🬭🬏   ", "█🬺🬹🬹🬿", "█▌ ▐█"},
	'm': {"        ", "        ", "🬹🬹🬹🬹🬹🬹🭑🬼", "█▌ █▌ █▌"},
	'd': {"     ", "   🬞🬭", "🭊🬹🬹🬻█", "🭕🬺🬹🬻█"},
}

// smooth draws r and returns how many columns it takes.
func (p page) smooth(x, y int, r rune, fg rgb, draw bool) int {
	g := smoothGlyphs[r]
	if draw {
		for i, row := range g {
			col := x
			for _, c := range row {
				if c != ' ' {
					p.set(col, y+i, c, fg, false)
				}
				col++
			}
		}
	}
	return ansi.StringWidth(g[0])
}

// slantless reports whether large numbers keep to half blocks, for a terminal
// that may not show the slanted characters. TPOM_DIGITS overrides.
func slantless(env func(string) string, goos string) bool {
	switch env("TPOM_DIGITS") {
	case "smooth":
		return false
	case "blocks":
		return true
	}
	return env("TERM_PROGRAM") == "Apple_Terminal" || env("TERM") == "linux" ||
		goos == "windows" && env("WT_SESSION") == ""
}

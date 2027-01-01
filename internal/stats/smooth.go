package stats

import (
	"fmt"

	"github.com/charmbracelet/x/ansi"
)

// smoothGlyphs are the largest digits, their signs and their units, drawn with slanted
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
	'd': {"     ", "   🬞🬭", "🭊🬹🬹🬻█", "🭕🬺🬹🬻█"},
	'.': {"  ", "  ", "  ", "🬹🬓"},
	'<': {" 🬞🬭", "🬵🬝🬀", "🬊🬺🬏", " 🬁🬂"},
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

// slantless reports whether large numbers keep to half blocks: in every
// terminal not known to draw all the slanted characters. TPOM_DIGITS overrides.
func slantless(env func(string) string) bool {
	switch env("TPOM_DIGITS") {
	case "smooth":
		return false
	case "blocks":
		return true
	}
	return !drawsSlants(env)
}

// drawsSlants reports whether the terminal draws U+1FB3C to U+1FB67 without
// help from a font.
func drawsSlants(env func(string) string) bool {
	// A multiplexer hides the terminal or keeps the name of an earlier one.
	if env("TMUX") != "" || env("STY") != "" || env("ZELLIJ") != "" {
		return false
	}
	version := env("TERM_PROGRAM_VERSION")
	switch env("TERM_PROGRAM") {
	case "WezTerm":
		// Its version starts with the date of the commit it was built from.
		return versionAtLeast(version, 20240506, 0)
	case "ghostty", "rex":
		return versionAtLeast(version, 1, 0)
	case "iTerm.app":
		return versionAtLeast(version, 3, 7)
	case "":
	default:
		return false
	}
	switch env("TERM") {
	case "xterm-kitty":
		// kitty gives no version, but sets this since 0.26; it draws them since 0.19.
		return env("KITTY_PUBLIC_KEY") != ""
	case "xterm-256color", "":
		switch {
		// Windows Terminal gives no version.
		case env("WT_SESSION") != "":
			return true
		case env("KONSOLE_VERSION") != "":
			return versionAtLeast(env("KONSOLE_VERSION"), 220400, 0)
		}
		return versionAtLeast(env("VTE_VERSION"), 6000, 0)
	}
	return false
}

func versionAtLeast(version string, major, minor int) bool {
	var a, b int
	// What does not parse stays 0, which is below every version asked for.
	fmt.Sscanf(version, "%d.%d", &a, &b)
	return a > major || a == major && b >= minor
}

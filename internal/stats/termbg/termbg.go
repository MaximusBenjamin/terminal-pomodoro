// Package termbg asks the terminal for its background colour, once.
//
// Bubble Tea asks too, in its init, through Lip Gloss, which keeps only dark or
// light. Go initialises packages in import path order as they become ready, so
// this one, which does not import Bubble Tea, asks first and hands Lip Gloss
// the answer. A terminal that stays silent costs 5 seconds a question.
package termbg

import (
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// Color is what the terminal answered, or termenv's guess when it did not.
var Color = termenv.BackgroundColor()

func init() {
	_, _, l := termenv.ConvertToRGB(Color).Hsl()
	lipgloss.SetHasDarkBackground(l < 0.5)
}

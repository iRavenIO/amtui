package ui

// Theme is the few colours the windows draw with besides the terminal's
// own: lines, the selection and boxes, for a dark or a light terminal, and
// Apple's red for today and for errors.
type Theme struct{ Dark bool }

const AppleRed = "#FF3B30"

// Line is the colour of grid lines and frames.
func (t Theme) Line() string {
	if t.Dark {
		return "#3A3A3C"
	}
	return "#D1D1D6"
}

// Sel is the background of what is selected.
func (t Theme) Sel() string {
	if t.Dark {
		return "#3A3A3C"
	}
	return "#E5E5EA"
}

// Pop is the background of popovers and the command line's menu.
func (t Theme) Pop() string {
	if t.Dark {
		return "#2C2C2E"
	}
	return "#F2F2F7"
}

// Accent is the blue of a selected row with the focus, as in macOS.
func (t Theme) Accent() string {
	if t.Dark {
		return "#0A84FF"
	}
	return "#007AFF"
}

package motion

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

const (
	// barWidth is how many cells a bar draws.
	barWidth = 30
	// lineInterval is the shortest time between two bars in a log.
	lineInterval = 100 * time.Millisecond
	// estimateAfter is when a bar starts showing the rest, since a
	// render's first moments skew the estimate.
	estimateAfter = time.Second
)

// ProgressBar returns a Progress callback that draws a bar on w: the
// frames written, the time spent, the time the rest is estimated to take and,
// when there are any, how many frames were drawn without the GPU. On a terminal it replaces one line; on a log, such as nsgo dev's
// console or a CI job, it prints a line at most every 100ms, since only
// complete lines show there. It ends the last line when the render
// completes; print a newline before an error reported after one.
func ProgressBar(w io.Writer) func(Progress) {
	return progressBar(w, isTerminal(w))
}

// isTerminal reports whether w writes to a terminal.
func isTerminal(w io.Writer) bool {
	f, ok := w.(interface{ Stat() (os.FileInfo, error) })
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// progressBar is ProgressBar with the terminal decided by the caller.
func progressBar(w io.Writer, terminal bool) func(Progress) {
	var (
		printed bool
		last    time.Duration
	)
	return func(p Progress) {
		line := progressLine(p)
		if terminal {
			fmt.Fprintf(w, "\r%s", line)
			if p.Done >= p.Total {
				fmt.Fprintln(w)
			}
			return
		}
		if printed && p.Done < p.Total && p.Elapsed-last < lineInterval {
			return
		}
		printed, last = true, p.Elapsed
		fmt.Fprintln(w, line)
	}
}

// progressLine is one update's text.
func progressLine(p Progress) string {
	filled, percent := 0, 0
	if p.Total > 0 {
		filled = p.Done * barWidth / p.Total
		percent = p.Done * 100 / p.Total
	}
	bar := strings.Repeat("█", filled) + strings.Repeat("░", barWidth-filled)
	line := fmt.Sprintf("[%s] %3d%% %d/%d  %7s elapsed",
		bar, percent, p.Done, p.Total, clock(p.Elapsed))
	if p.Elapsed >= estimateAfter || p.Done >= p.Total {
		line += fmt.Sprintf("  %7s left", clock(p.Remaining))
	}
	if p.Software > 0 {
		line += fmt.Sprintf("  %d without GPU", p.Software)
	}
	return line
}

// clock writes d as minutes and seconds, with tenths under a minute,
// or hours, minutes and seconds.
func clock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d < time.Minute {
		tenths := int(d / (100 * time.Millisecond))
		return fmt.Sprintf("0:%02d.%d", tenths/10, tenths%10)
	}
	total := int(d / time.Second)
	if h := total / 3600; h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, total/60%60, total%60)
	}
	return fmt.Sprintf("%d:%02d", total/60, total%60)
}

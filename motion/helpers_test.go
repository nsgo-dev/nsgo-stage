package motion

import (
	"math"
	"time"
)

// lasting returns how long n frames last, at 30 a second unless fps says.
func lasting(n int, fps ...float64) time.Duration {
	rate := 30.0
	if len(fps) > 0 {
		rate = fps[0]
	}
	return time.Duration(math.Round(float64(n) / rate * float64(time.Second)))
}

// drawn is one track drawn by draw from the first frame to the last.
func drawn(draw Draw) []Track {
	return []Track{{Clips: []Clip{{Source: draw}}}}
}

// crossing is one track of two clips that each show for n frames, at 30 a
// second, the last over of the first's in a transition into the second.
func crossing(n, over int, t Transition, a, b Draw) []Track {
	half := over / 2
	t.Duration = lasting(over)
	return []Track{{Clips: InOrder(
		Clip{Source: a, Duration: lasting(n - over + half)},
		Clip{Source: b, Duration: lasting(n - half), In: lasting(half), Enter: t},
	)}}
}

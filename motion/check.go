package motion

import (
	"cmp"
	"context"
	"fmt"
	"image"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/core"
)

// CheckOptions set which frames Check looks at and what it reports. The
// zero value's thresholds are lenient, so that what it reports is worth a
// look; tighten them for a stricter brief.
type CheckOptions struct {
	// From and To choose the frames, From up to before To; To 0 is the
	// composition's end.
	From, To int
	// Every is how many frames apart the samples are, a tenth of a second
	// when 0.
	Every int
	// SafeArea is how far inside the frame's edges text must stay, in
	// points: 0 is the frame itself, and a negative edge lets text run
	// that far past it.
	SafeArea core.Edges
	// MinContrast is the least contrast text needs, from 1 to 21 as WCAG
	// measures it; 0 is 2. WCAG itself asks 3 of large text and 4.5 of
	// other text. 1 reports none.
	MinContrast float64
	// WordsPerSecond is how fast viewers read words, 5 when 0, and
	// CharactersPerSecond how fast they read Chinese characters and
	// Japanese kana, which count one by one, 12 when 0. An infinite speed
	// reports no text of its kind.
	WordsPerSecond, CharactersPerSecond float64
	// Workers is how many frames rasterize at once, the number of CPUs
	// when 0.
	Workers int
}

// Problem is what a Finding is about.
type Problem string

const (
	// TextOutside is text at rest past the frame or its safe area. Value
	// is by how many points, and Limit 0.
	TextOutside Problem = "outside"
	// TextFaint is text at rest that barely differs from what is around
	// it. Value is its contrast, and Limit CheckOptions.MinContrast.
	TextFaint Problem = "faint"
	// TextBrief is text gone before it can be read. Value is the seconds
	// it shows, at most, and Limit the seconds reading it takes.
	TextBrief Problem = "brief"
)

// Finding is a text of a composition and what Check measured of it.
type Finding struct {
	Problem Problem
	// Text is what the frame draws. Texts side by side on a line, and for
	// TextBrief the lines of a paragraph, are one, joined.
	Text string
	// Frame is a frame to see it in, and Box where the text is there, in
	// points.
	Frame int
	Box   core.Bounds
	// From and To are the frames sampled first and last that show it.
	From, To int
	// Value is what was measured, and Limit what it was held to.
	Value, Limit float64
}

// String describes f on one line.
func (f Finding) String() string {
	b := f.Box
	where := fmt.Sprintf("frame %d: %q at (%.0f, %.0f) %.0f×%.0f", f.Frame, f.Text, b.Origin.X, b.Origin.Y, b.Size.Width, b.Size.Height)
	switch f.Problem {
	case TextOutside:
		return fmt.Sprintf("%s is %.1f points outside", where, f.Value)
	case TextFaint:
		return fmt.Sprintf("%s has contrast %.2f, under %.2f", where, f.Value, f.Limit)
	case TextBrief:
		return fmt.Sprintf("%s shows for %.2f s and takes %.2f s to read", where, f.Value, f.Limit)
	}
	return fmt.Sprintf("%s: %s %v, limit %v", where, f.Problem, f.Value, f.Limit)
}

// Check looks for text that viewers would miss: outside the frame, too
// faint, or gone too soon. It samples the composition's frames, finds the
// texts they draw, inside pictures, 3D transforms and scenes too, and
// follows each from sample to sample. What it returns are measurements,
// for the caller to weigh; an error means only that a frame failed to
// render.
//
// Where a text is and how it contrasts are judged only while it rests: not
// while it moves, fades or is in a transition between scenes. One moment
// at rest that is right is enough, and text that something covers is not
// judged. Text without a letter or digit is ignored, and a composition of
// one frame has no reading time.
//
// Contrast is WCAG 2's, (L1 + 0.05) / (L2 + 0.05), of the relative
// luminances of the glyphs' pixels and of those right around them in the
// rendered frame, so an outline, a shadow or glass counts as it looks. It
// is taken per em of the text's length, and the text's is the one a
// quarter of it falls below. Text over transparent pixels has none.
func Check(ctx context.Context, comp Composition, opts CheckOptions) ([]Finding, error) {
	if comp.Frames == 0 {
		comp.Frames = 1
	}
	if err := comp.Validate(); err != nil {
		return nil, err
	}
	from, to, err := Options{From: opts.From, To: opts.To}.span(comp)
	if err != nil {
		return nil, err
	}
	if opts.Every <= 0 {
		opts.Every = max(int(comp.fps()/10), 1)
	}
	if opts.MinContrast == 0 {
		opts.MinContrast = 2
	}
	if opts.WordsPerSecond == 0 {
		opts.WordsPerSecond = 5
	}
	if opts.CharactersPerSecond == 0 {
		opts.CharactersPerSecond = 12
	}
	// Text at rest does not blur.
	comp.MotionBlur = MotionBlur{}
	fonts.RLock()
	defer fonts.RUnlock()

	c := &checker{comp: comp, opts: opts, shapes: map[glyphsKey]*glyphs{}}
	for i := from; i < to; i += opts.Every {
		c.frames = append(c.frames, i)
	}
	if last := to - 1; c.frames[len(c.frames)-1] != last {
		c.frames = append(c.frames, last)
	}
	if err := c.follow(ctx); err != nil {
		return nil, err
	}
	if err := c.measure(ctx); err != nil {
		return nil, err
	}
	return c.report(ctx, from, to)
}

// checker is a Check under way.
type checker struct {
	comp   Composition
	opts   CheckOptions
	frames []int // sampled
	tracks []*track
	mu     sync.Mutex
	shapes map[glyphsKey]*glyphs
}

// track is a text followed from sample to sample.
type track struct {
	text string // the longest it was, for text typed on
	key  string
	seen []sighting
	// contrast is the best measured at rest, in seen[at]; 0 when it could
	// not be.
	contrast float64
	at       int
}

// sighting is a track's text in a sample.
type sighting struct {
	sample int
	run    textRun
	rests  bool
	// contrast is what was measured, 0 when it was not.
	contrast float64
}

// follow records the sampled frames and follows their texts.
func (c *checker) follow(ctx context.Context) error {
	pics, fx := newPictures(c.comp.scale(), false), newEffects()
	scale := c.comp.scale()
	// Text that blinks is the same text.
	gap := max(int(math.Round(c.comp.fps()/2/float64(c.opts.Every))), 1)
	var open []*track
	for i, index := range c.frames {
		if err := ctx.Err(); err != nil {
			return err
		}
		f := c.comp.frame(float64(index))
		f.unseen = true
		d, err := c.comp.drawFrame(f, pics, fx)
		if err != nil {
			return fmt.Errorf("motion: frame %d: %w", index, err)
		}
		w := textWalk{spans: fx.joins}
		w.pics, w.fx = pics.take(i+1), fx.take()
		w.drawing(d, projectionOf(matrix{scale, 0, 0, scale, 0, 0}), everything, 1, false)
		runs := oneOfEach(w.runs)
		open = slices.DeleteFunc(open, func(t *track) bool { return i-t.last().sample > gap })
		open = append(open, c.match(open, runs, i)...)
	}
	for _, t := range c.tracks {
		t.settle(len(c.frames) == 1, c.comp.fps()/float64(c.opts.Every))
	}
	return nil
}

// oneOfEach drops texts nobody can see or read, and keeps one of the
// copies a frame draws of a text over itself for a shadow, an outline or a
// highlight: the one that shows the most.
func oneOfEach(runs []textRun) []textRun {
	var out []textRun
	shows := func(r textRun) float64 {
		b := r.box.intersect(r.clip)
		if b.empty() {
			return 0
		}
		return (b.x1 - b.x0) * (b.y1 - b.y0) * r.alpha
	}
next:
	for _, r := range runs {
		if r.alpha < 0.03 || !strings.ContainsFunc(r.op.Text, readable) || r.box.intersect(r.clip).empty() {
			continue
		}
		for i, o := range out {
			if o.op.Text != r.op.Text || o.joining != r.joining || !o.box.near(r.box) {
				continue
			}
			// The later is on top, but an outline is not what is read.
			better := shows(r) >= 0.95*shows(o)
			if o.op.Kind != r.op.Kind {
				better = r.op.Kind == core.DrawFillText
			}
			if better {
				out[i] = r
			}
			continue next
		}
		out = append(out, r)
	}
	return out
}

func readable(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// near reports whether two boxes mostly cover each other.
func (b box) near(o box) bool {
	i := b.intersect(o)
	if i.empty() {
		return false
	}
	area := func(b box) float64 { return (b.x1 - b.x0) * (b.y1 - b.y0) }
	return area(i) >= 0.5*max(area(b), area(o))
}

func (b box) distance(o box) float64 {
	return math.Hypot(b.x0+b.x1-o.x0-o.x1, b.y0+b.y1-o.y0-o.y1) / 2
}

// sameText returns text with its numbers alike, so that a counter is one
// text however it counts.
func sameText(text string) string {
	var b strings.Builder
	number := false
	for i, r := range text {
		if unicode.IsDigit(r) {
			if !number {
				b.WriteByte('0')
			}
			number = true
			continue
		}
		// Signs before a digit and marks inside a number belong to it.
		next := i + len(string(r))
		if next < len(text) && '0' <= text[next] && text[next] <= '9' &&
			(strings.ContainsRune("+-−", r) || number && strings.ContainsRune(".,", r)) {
			continue
		}
		number = false
		b.WriteRune(r)
	}
	return b.String()
}

func (t *track) last() *sighting { return &t.seen[len(t.seen)-1] }

// match adds the runs of a sample to the open tracks they continue, each to
// the nearest, and returns new tracks for the others.
func (c *checker) match(open []*track, runs []textRun, sample int) (started []*track) {
	keys := make([]string, len(runs))
	taken := make([]bool, len(runs))
	for i, r := range runs {
		keys[i] = sameText(r.op.Text)
	}
	// pass takes the closest pairs that fit first.
	pass := func(fits func(t *track, i int) bool) {
		type pair struct {
			t *track
			i int
			d float64
		}
		var pairs []pair
		for _, t := range open {
			if t.last().sample == sample {
				continue
			}
			for i := range runs {
				if !taken[i] && fits(t, i) {
					pairs = append(pairs, pair{t, i, t.last().run.box.distance(runs[i].box)})
				}
			}
		}
		slices.SortStableFunc(pairs, func(a, b pair) int { return cmp.Compare(a.d, b.d) })
		for _, p := range pairs {
			if taken[p.i] || p.t.last().sample == sample {
				continue
			}
			taken[p.i] = true
			p.t.seen = append(p.t.seen, sighting{sample: sample, run: runs[p.i]})
			p.t.key = keys[p.i]
			if text := runs[p.i].op.Text; len(text) >= len(p.t.text) {
				p.t.text = text
			}
		}
	}
	pass(func(t *track, i int) bool { return t.last().run.op.Text == runs[i].op.Text })
	// A number counting, and text typed on or erased, change in place.
	pass(func(t *track, i int) bool {
		a, b := t.last().run.op.Text, runs[i].op.Text
		if len(a) > len(b) {
			a, b = b, a
		}
		return t.last().run.box.overlaps(runs[i].box) &&
			(t.key == keys[i] || strings.HasPrefix(b, a) || strings.HasSuffix(b, a))
	})
	for i, r := range runs {
		if !taken[i] {
			t := &track{text: r.op.Text, key: keys[i], seen: []sighting{{sample: sample, run: r}}}
			started = append(started, t)
		}
	}
	c.tracks = append(c.tracks, started...)
	return started
}

// settle finds the samples a text rests in: steady against the samples
// before and after it, and in no transition. still is a composition of one
// sample, where everything rests; rate is samples per second.
func (t *track) settle(still bool, rate float64) {
	steady := func(a, b *sighting) bool {
		if b.sample-a.sample != 1 {
			return true
		}
		if a.run.joining != b.run.joining {
			return !a.run.joining || !b.run.joining
		}
		// A slow drift, under half an em a second, is as good as rest.
		most := 0.5 * min(a.run.em, b.run.em) / rate
		p, q := a.run.box, b.run.box
		moved := max(math.Abs(p.y0-q.y0), math.Abs(p.y1-q.y1), min(math.Abs(p.x0-q.x0), math.Abs(p.x1-q.x1), math.Abs(p.x0+p.x1-q.x0-q.x1)/2))
		return moved <= most && math.Abs(a.run.alpha-b.run.alpha) <= 0.03 && math.Abs(a.run.em/b.run.em-1) <= 0.03
	}
	for i := range t.seen {
		s := &t.seen[i]
		before := i > 0 && t.seen[i-1].sample == s.sample-1
		after := i+1 < len(t.seen) && t.seen[i+1].sample == s.sample+1
		s.rests = !s.run.joining && (before || after || still) &&
			(!before || steady(&t.seen[i-1], s)) && (!after || steady(s, &t.seen[i+1]))
	}
}

// measure renders as few of the sampled frames as show each text at rest,
// a long rest at up to three moments, and measures the contrast there.
func (c *checker) measure(ctx context.Context) error {
	if c.opts.MinContrast <= 1 {
		return nil
	}
	// A need is a stretch of rest to measure in one of its samples.
	var needs [][]int
	rate := c.comp.fps() / float64(c.opts.Every)
	for _, t := range c.tracks {
		var rests []int
		clearest := &sighting{}
		for i, s := range t.seen {
			if s.rests {
				rests = append(rests, s.sample)
				if s.run.alpha > clearest.run.alpha+0.1 {
					clearest = &t.seen[i]
				}
			}
		}
		// Text that stops for a moment, as while it is typed, is on its way.
		if len(rests) < min(int(rate*0.4), len(c.frames)) || len(rests) == 0 {
			continue
		}
		n := min(1+int(float64(len(rests))/rate/2), 3)
		for i := range n {
			needs = append(needs, rests[i*len(rests)/n:(i+1)*len(rests)/n])
		}
		if clearest.sample != rests[0] {
			needs = append(needs, []int{clearest.sample})
		}
	}
	var chosen []int
	for len(needs) > 0 {
		count := make([]int, len(c.frames))
		best := 0
		for _, n := range needs {
			for _, s := range n {
				if count[s]++; count[s] > count[best] {
					best = s
				}
			}
		}
		chosen = append(chosen, best)
		needs = slices.DeleteFunc(needs, func(n []int) bool { return slices.Contains(n, best) })
	}
	slices.Sort(chosen)
	err := c.render(ctx, c.comp, chosen, func(sample int, img *image.RGBA) error {
		for _, t := range c.tracks {
			for i := range t.seen {
				if s := &t.seen[i]; s.sample == sample && s.rests {
					in, err := c.glyphs(s.run)
					if err != nil {
						return err
					}
					s.contrast = in.contrast(img, s.run)
				}
			}
		}
		return nil
	})
	for _, t := range c.tracks {
		for i, s := range t.seen {
			if s.contrast > t.contrast {
				t.contrast, t.at = s.contrast, i
			}
		}
	}
	return err
}

// render renders samples of comp and hands each to fn, several at once.
func (c *checker) render(ctx context.Context, comp Composition, samples []int, fn func(sample int, img *image.RGBA) error) error {
	if len(samples) == 0 {
		return nil
	}
	opts := Options{Workers: min(Options{Workers: c.opts.Workers}.workers(), len(samples))}
	i := 0
	return eachOnWorkers(opts.workers(), func(run func(int, *image.RGBA) error) error {
		return renderEach(ctx, comp, opts, time.Now(), len(samples), func(i int) int { return c.frames[samples[i]] },
			func(_ int, img *image.RGBA) error {
				i++
				return run(samples[i-1], img)
			})
	}, fn)
}

// report turns what was measured into findings, in the order of the frames.
func (c *checker) report(ctx context.Context, from, to int) ([]Finding, error) {
	var out []suspect
	for _, g := range c.lines(false) {
		outside, err := c.outside(g)
		if err != nil {
			return nil, err
		}
		out = append(out, outside...)
		out = append(out, c.faint(g)...)
	}
	if c.comp.Frames > 1 {
		for _, g := range c.lines(true) {
			if s, ok := c.brief(g, from, to); ok {
				out = append(out, s)
			}
		}
	}
	out, err := c.uncovered(ctx, out)
	if err != nil {
		return nil, err
	}
	findings := make([]Finding, len(out))
	for i, s := range out {
		findings[i] = s.Finding
	}
	slices.SortStableFunc(findings, func(a, b Finding) int { return a.Frame - b.Frame })
	return findings, nil
}

// suspect is a finding and the texts it is about where it was made.
type suspect struct {
	Finding
	sample int
	runs   []textRun
}

// suspectOf joins the texts of tracks, in the sample at gives, into one.
func (c *checker) suspectOf(p Problem, tracks []*track, at func(*track) *sighting) suspect {
	s := suspect{sample: at(tracks[0]).sample}
	s.Problem, s.Frame = p, c.frames[s.sample]
	s.From, s.To = c.comp.Frames, 0
	b := nothing
	var text string
	for i, t := range tracks {
		r := at(t).run
		if i > 0 {
			before := s.runs[i-1]
			last, _ := utf8.DecodeLastRuneInString(text)
			first, _ := utf8.DecodeRuneInString(t.text)
			// Letters drawn one by one are a word; a gap or a new line
			// parts words, though not Chinese or Japanese.
			apart := r.box.x0-before.box.x1 > 0.18*r.em || r.box.y1 > before.box.y1+0.5*r.em
			if apart && !unicode.IsSpace(last) && !(ideograph(last) && ideograph(first)) {
				text += " "
			}
		}
		text += t.text
		b = b.union(r.box)
		s.runs = append(s.runs, r)
		s.From = min(s.From, c.frames[t.seen[0].sample])
		s.To = max(s.To, c.frames[t.last().sample])
	}
	s.Text = strings.TrimSpace(text)
	k := c.comp.scale()
	s.Box = core.Bounds{
		Origin: core.Point{X: core.Points(b.x0 / k), Y: core.Points(b.y0 / k)},
		Size:   core.Size{Width: core.Points((b.x1 - b.x0) / k), Height: core.Points((b.y1 - b.y0) / k)},
	}
	return s
}

// lines groups the tracks that rest side by side on a line, as words or
// colors drawn one by one do, and with paragraphs also those that rest
// under one another in one style, each group in reading order.
func (c *checker) lines(paragraphs bool) [][]*track {
	group := map[*track]*track{}
	var root func(t *track) *track
	root = func(t *track) *track {
		if p := group[t]; p != nil && p != t {
			r := root(p)
			group[t] = r
			return r
		}
		return t
	}
	// The texts that rest in each sample, looked up where some text is
	// halfway through its rest.
	type at struct {
		t *track
		r textRun
	}
	rests := make([][]at, len(c.frames))
	look := map[int]bool{}
	for _, t := range c.tracks {
		var mine []int
		for _, s := range t.seen {
			if s.rests {
				rests[s.sample] = append(rests[s.sample], at{t, s.run})
				mine = append(mine, s.sample)
			}
		}
		if len(mine) > 0 {
			look[mine[len(mine)/2]] = true
		}
	}
	for s := range look {
		for i, a := range rests[s] {
			for _, b := range rests[s][i+1:] {
				if beside(a.r, b.r) || beside(b.r, a.r) || paragraphs && (under(a.r, b.r) || under(b.r, a.r)) {
					group[root(b.t)] = root(a.t)
				}
			}
		}
	}
	index := map[*track]int{}
	var out [][]*track
	for _, t := range c.tracks {
		r := root(t)
		i, ok := index[r]
		if !ok {
			i = len(out)
			index[r] = i
			out = append(out, nil)
		}
		out[i] = append(out[i], t)
	}
	for _, g := range out {
		slices.SortStableFunc(g, func(a, b *track) int {
			p, q := a.rest().run, b.rest().run
			if math.Abs(p.box.y1-q.box.y1) > 0.5*min(p.em, q.em) {
				return cmp.Compare(p.box.y1, q.box.y1)
			}
			return cmp.Compare(p.box.x0, q.box.x0)
		})
	}
	return out
}

// rest returns t halfway through its rest, or of all if it never rests.
func (t *track) rest() *sighting {
	var rests []*sighting
	for i := range t.seen {
		if t.seen[i].rests {
			rests = append(rests, &t.seen[i])
		}
	}
	if len(rests) == 0 {
		return &t.seen[len(t.seen)/2]
	}
	return rests[len(rests)/2]
}

// beside reports whether b goes on the line where a ends.
func beside(a, b textRun) bool {
	em := max(a.em, b.em)
	gap := b.box.x0 - a.box.x1
	return min(a.em, b.em) > 0.9*em && math.Abs(a.box.y1-b.box.y1) < 0.2*em && -0.3*em < gap && gap < 0.6*em
}

// under reports whether b is the line after a in a paragraph.
func under(a, b textRun) bool {
	f, g := a.op.Font, b.op.Font
	if f.Family != g.Family || f.Weight != g.Weight || math.Abs(a.em-b.em) > 0.02*a.em {
		return false
	}
	step := (b.box.y1 - a.box.y1) / a.em
	near := func(x, y float64) bool { return math.Abs(x-y) < 0.15*a.em }
	return 0.8 < step && step < 1.7 && (near(a.box.x0, b.box.x0) || near(a.box.x1, b.box.x1) || near(a.box.x0+a.box.x1, b.box.x0+b.box.x1))
}

// outside finds the texts of a line that rest past the safe area and never
// in it.
func (c *checker) outside(line []*track) ([]suspect, error) {
	k := c.comp.scale()
	frame := box{0, 0, float64(c.comp.Width), float64(c.comp.Height)}
	e := c.opts.SafeArea
	area := box{float64(e.Left) * k, float64(e.Top) * k, frame.x1 - float64(e.Right)*k, frame.y1 - float64(e.Bottom)*k}
	past := func(b box) float64 {
		return max(area.x0-b.x0, area.y0-b.y0, b.x1-area.x1, b.y1-area.y1)
	}
	var out []*track
	least := map[*track]*sighting{}
	worst := 0.0
	for _, t := range line {
		var at *sighting
		by := math.Inf(1)
		shown := false
		for i := range t.seen {
			if t.seen[i].run.box.intersect(t.seen[i].run.clip).overlaps(frame) {
				shown = true
				break
			}
		}
		for i := range t.seen {
			s := &t.seen[i]
			if !s.rests {
				continue
			}
			b := s.run.box.intersect(s.run.clip)
			if past(b) > 1 {
				// The line reaches past; the glyphs may not.
				in, err := c.glyphs(s.run)
				if err != nil {
					return nil, err
				}
				b = in.bounds(s.run).intersect(s.run.clip)
			}
			if b.empty() || shown && !b.overlaps(frame) {
				// Hidden by a clip, or waiting off screen.
				continue
			}
			if p := past(b); p < by {
				at, by = s, p
			}
		}
		if at != nil && by > 1 {
			out = append(out, t)
			least[t] = at
			worst = max(worst, by)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	s := c.suspectOf(TextOutside, out, func(t *track) *sighting { return least[t] })
	s.Value = worst / k
	return []suspect{s}, nil
}

// faint finds the texts of a line whose best contrast is too low.
func (c *checker) faint(line []*track) []suspect {
	var out []*track
	least := math.Inf(1)
	for _, t := range line {
		if t.contrast > 0 && t.contrast < c.opts.MinContrast {
			out = append(out, t)
			least = min(least, t.contrast)
		}
	}
	if len(out) == 0 {
		return nil
	}
	s := c.suspectOf(TextFaint, out, func(t *track) *sighting { return &t.seen[t.at] })
	s.Value, s.Limit = least, c.opts.MinContrast
	return []suspect{s}
}

// brief reports whether a paragraph is gone before it can be read. Samples
// miss up to a step at both ends of the time it shows, which counts for it.
func (c *checker) brief(g []*track, from, to int) (suspect, bool) {
	frame := box{0, 0, float64(c.comp.Width), float64(c.comp.Height)}
	first, last := math.MaxInt, -1
	for _, t := range g {
		most := 0.0
		for _, s := range t.seen {
			most = max(most, s.run.alpha)
		}
		for _, s := range t.seen {
			// Mostly faded, it is not read.
			if s.run.alpha >= most/2 && s.run.box.intersect(s.run.clip).overlaps(frame) {
				first, last = min(first, s.sample), max(last, s.sample)
			}
		}
	}
	if last < 0 || first == 0 && from > 0 || last == len(c.frames)-1 && to < c.comp.Frames {
		return suspect{}, false
	}
	start, end := c.frames[first], c.frames[last]+1
	if first > 0 {
		start = c.frames[first-1] + 1
	}
	if last+1 < len(c.frames) {
		end = c.frames[last+1]
	}
	s := c.suspectOf(TextBrief, g, (*track).rest)
	s.Value, s.Limit = float64(end-start)/c.comp.fps(), c.reading(s.Text)
	return s, s.Value < s.Limit
}

// reading returns the seconds reading text takes: its Chinese characters
// and kana one by one, and words elsewhere.
func (c *checker) reading(text string) float64 {
	var words, characters int
	word := false
	for _, r := range text {
		switch {
		case ideograph(r):
			characters++
			word = false
		case readable(r):
			if !word {
				words++
			}
			word = true
		case unicode.IsSpace(r):
			word = false
		}
	}
	return float64(words)/c.opts.WordsPerSecond + float64(characters)/c.opts.CharactersPerSecond
}

func ideograph(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana)
}

// uncovered drops the suspects something drawn later hides: painting them
// black or white would change nothing.
func (c *checker) uncovered(ctx context.Context, all []suspect) ([]suspect, error) {
	var samples []int
	for _, s := range all {
		samples = append(samples, s.sample)
	}
	slices.Sort(samples)
	samples = slices.Compact(samples)
	var painted [2]map[int]*image.RGBA
	for i, color := range []core.Color{core.RGB(0), core.RGB(0xffffff)} {
		painted[i] = map[int]*image.RGBA{}
		var mu sync.Mutex
		err := c.render(ctx, repainted(c.comp, color), samples, func(sample int, img *image.RGBA) error {
			mu.Lock()
			defer mu.Unlock()
			painted[i][sample] = img
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	var out []suspect
	for _, s := range all {
		hidden := true
		for _, r := range s.runs {
			in, err := c.glyphs(r)
			if err != nil {
				return nil, err
			}
			if in.shows(painted[0][s.sample], painted[1][s.sample], r) {
				hidden = false
				break
			}
		}
		if !hidden {
			out = append(out, s)
		}
	}
	return out, nil
}

// repainted returns comp with all its text in color.
func repainted(comp Composition, color core.Color) Composition {
	paint := func(d *core.Drawing) {
		ops := make([]core.DrawOp, 0, len(d.Ops))
		for _, op := range d.Ops {
			if op.Kind != core.DrawFillText && op.Kind != core.DrawStrokeText {
				ops = append(ops, op)
				continue
			}
			ops = append(ops, core.DrawOp{Kind: core.DrawSave},
				core.DrawOp{Kind: core.DrawFillColor, Color: color}, core.DrawOp{Kind: core.DrawStrokeColor, Color: color},
				op, core.DrawOp{Kind: core.DrawRestore})
		}
		d.Ops = ops
	}
	draw := comp.Draw
	comp.Draw = func(d *core.Drawing, f Frame) {
		f.pics.repaint, f.effects.repaint = paint, paint
		draw(d, f)
		paint(d)
	}
	return comp
}

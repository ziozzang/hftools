package progress

import (
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	speedWindow   = 2 * time.Second
	etaWindow     = 6 * time.Second
	minRateWindow = 150 * time.Millisecond
	sparkStep     = 500 * time.Millisecond
	sparkHistory  = 10
)

var (
	sparkLevels  = []rune{'▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}
	spinnerRunes = []rune{'⠋', '⠙', '⠹', '⠸', '⠼', '⠴', '⠦', '⠧', '⠇', '⠏'}
)

// Counter accepts incremental byte progress updates. Both *Bar and *SubBar
// implement Counter, and MultiCounter fans updates out to several Counters.
type Counter interface {
	Add(n int64)
}

type multiCounter struct {
	counters []Counter
}

func (m multiCounter) Add(n int64) {
	for _, c := range m.counters {
		if c != nil {
			c.Add(n)
		}
	}
}

// MultiCounter returns a Counter that forwards Add calls to every non-nil counter.
func MultiCounter(counters ...Counter) Counter {
	filtered := make([]Counter, 0, len(counters))
	for _, c := range counters {
		if c != nil {
			filtered = append(filtered, c)
		}
	}
	return multiCounter{counters: filtered}
}

type countingWriter struct {
	w       io.Writer
	counter Counter
}

func (cw countingWriter) Write(p []byte) (int, error) {
	if cw.w == nil {
		if cw.counter != nil {
			cw.counter.Add(int64(len(p)))
		}
		return len(p), nil
	}
	n, err := cw.w.Write(p)
	if n > 0 && cw.counter != nil {
		cw.counter.Add(int64(n))
	}
	return n, err
}

// ProxyWriter wraps w so every written byte is also reported to counters.
// If w is nil, bytes are discarded after updating counters.
func ProxyWriter(w io.Writer, counters ...Counter) io.Writer {
	return countingWriter{w: w, counter: MultiCounter(counters...)}
}

type countingReader struct {
	r       io.Reader
	counter Counter
}

func (cr countingReader) Read(p []byte) (int, error) {
	n, err := cr.r.Read(p)
	if n > 0 && cr.counter != nil {
		cr.counter.Add(int64(n))
	}
	return n, err
}

// ProxyReader wraps r so every read byte is also reported to counters.
func ProxyReader(r io.Reader, counters ...Counter) io.Reader {
	return countingReader{r: r, counter: MultiCounter(counters...)}
}

type rateSample struct {
	t     time.Time
	bytes int64
}

// rateTracker computes sliding-window throughput, smoothed ETA rate, and a
// rolling sparkline of recent traffic buckets. It is owned by renderMu.
type rateTracker struct {
	started        time.Time
	samples        []rateSample
	sparkBuckets   []float64
	sparkLastTime  time.Time
	sparkLastBytes int64
	lastRate       float64
	tick           int
}

func newRateTracker(started time.Time) rateTracker {
	return rateTracker{
		started:       started,
		samples:       []rateSample{{t: started, bytes: 0}},
		sparkLastTime: started,
	}
}

// update records the cumulative transferred bytes (excluding cached/resumed
// bytes) at time now, returning the recent speed (bytes/sec) and a smoother
// ETA speed (bytes/sec).
func (rt *rateTracker) update(now time.Time, transferred int64) (recentRate, etaRate float64) {
	rt.tick++
	if transferred < 0 {
		transferred = 0
	}
	if len(rt.samples) > 0 && transferred < rt.samples[len(rt.samples)-1].bytes {
		// Progress rolled back (e.g., hash-failure retry from zero); reset history.
		rt.samples = []rateSample{{t: now, bytes: transferred}}
		rt.sparkBuckets = nil
		rt.sparkLastTime = now
		rt.sparkLastBytes = transferred
		rt.lastRate = 0
		return 0, 0
	}

	if len(rt.samples) == 0 || now.After(rt.samples[len(rt.samples)-1].t) {
		rt.samples = append(rt.samples, rateSample{t: now, bytes: transferred})
	} else {
		rt.samples[len(rt.samples)-1].bytes = transferred
	}

	// Prune samples older than etaWindow while keeping one anchor just before
	// the cutoff so window calculations remain smooth.
	cutoff := now.Add(-etaWindow - time.Second)
	drop := 0
	for drop < len(rt.samples)-2 && rt.samples[drop+1].t.Before(cutoff) {
		drop++
	}
	if drop > 0 {
		rt.samples = append(rt.samples[:0], rt.samples[drop:]...)
	}

	recentRate = rt.windowRate(now, transferred, speedWindow)
	etaRate = rt.windowRate(now, transferred, etaWindow)
	rt.lastRate = recentRate

	// Advance sparkline buckets in fixed sparkStep increments.
	if dt := now.Sub(rt.sparkLastTime); dt >= sparkStep {
		delta := transferred - rt.sparkLastBytes
		if delta < 0 {
			delta = 0
		}
		if delta == 0 {
			steps := int(dt / sparkStep)
			if steps > sparkHistory {
				steps = sparkHistory
			}
			for i := 0; i < steps; i++ {
				rt.pushSpark(0)
			}
		} else {
			rt.pushSpark(float64(delta) / dt.Seconds())
		}
		rt.sparkLastTime = now
		rt.sparkLastBytes = transferred
	}

	return recentRate, etaRate
}

func (rt *rateTracker) windowRate(now time.Time, transferred int64, window time.Duration) float64 {
	target := now.Add(-window)
	anchor := rt.samples[0]
	for i := len(rt.samples) - 1; i >= 0; i-- {
		if !rt.samples[i].t.After(target) {
			anchor = rt.samples[i]
			break
		}
	}
	dt := now.Sub(anchor.t)
	if dt < minRateWindow {
		dt = now.Sub(rt.started)
		if dt <= 0 {
			return 0
		}
		if transferred <= 0 {
			return 0
		}
		return float64(transferred) / dt.Seconds()
	}
	delta := transferred - anchor.bytes
	if delta <= 0 {
		return 0
	}
	return float64(delta) / dt.Seconds()
}

func (rt *rateTracker) pushSpark(rate float64) {
	if len(rt.sparkBuckets) >= sparkHistory {
		copy(rt.sparkBuckets, rt.sparkBuckets[1:])
		rt.sparkBuckets[len(rt.sparkBuckets)-1] = rate
		return
	}
	rt.sparkBuckets = append(rt.sparkBuckets, rate)
}

// sparkline renders the most recent width throughput buckets using Unicode
// block characters ('▁'..'█') and '·' for idle buckets.
func (rt *rateTracker) sparkline(width int) string {
	if width <= 0 {
		return ""
	}
	vals := make([]float64, width)
	src := rt.sparkBuckets
	if len(src) == 0 && rt.lastRate > 0 {
		// Show immediate activity before the first full sparkStep elapses.
		vals[width-1] = rt.lastRate
	} else {
		if len(src) > width {
			src = src[len(src)-width:]
		}
		offset := width - len(src)
		copy(vals[offset:], src)
	}
	peak := rt.lastRate
	for _, v := range vals {
		if v > peak {
			peak = v
		}
	}
	out := make([]rune, width)
	for i, v := range vals {
		if v <= 0 || peak <= 0 {
			out[i] = '·'
			continue
		}
		idx := int(math.Round((v / peak) * float64(len(sparkLevels)-1)))
		if idx < 0 {
			idx = 0
		}
		if idx >= len(sparkLevels) {
			idx = len(sparkLevels) - 1
		}
		out[i] = sparkLevels[idx]
	}
	return string(out)
}

// SubBar tracks a secondary progress line (such as the currently transferring
// or hashing file) rendered directly beneath its parent Bar on interactive
// terminals.
type SubBar struct {
	parent       *Bar
	total        int64
	done         atomic.Int64
	rateBase     atomic.Int64
	labelMu      sync.RWMutex
	label        string
	labelVersion atomic.Int64
	started      time.Time
	tracker      rateTracker
	once         sync.Once
}

func (s *SubBar) Add(n int64) {
	if s == nil {
		return
	}
	s.done.Add(n)
}

func (s *SubBar) AddCompleted(n int64) {
	if s == nil {
		return
	}
	s.done.Add(n)
	s.rateBase.Add(n)
}

func (s *SubBar) Done() int64 {
	if s == nil {
		return 0
	}
	return s.done.Load()
}

func (s *SubBar) SetDone(n int64) {
	if s == nil {
		return
	}
	s.done.Store(n)
	s.rateBase.Store(n)
}

func (s *SubBar) SetLabel(label string) {
	if s == nil {
		return
	}
	s.labelMu.Lock()
	s.label = label
	s.labelMu.Unlock()
	s.labelVersion.Add(1)
}

func (s *SubBar) Finish() {
	if s == nil || s.parent == nil {
		return
	}
	s.once.Do(func() {
		s.parent.clearSubIf(s)
	})
}

type Bar struct {
	out           io.Writer
	total         int64
	done          atomic.Int64
	rateBase      atomic.Int64
	labelMu       sync.RWMutex
	renderMu      sync.Mutex
	label         string
	labelVersion  atomic.Int64
	interactive   bool
	stop          chan struct{}
	stopped       chan struct{}
	started       time.Time
	once          sync.Once
	lastDone      int64
	lastVersion   int64
	tracker       rateTracker
	sub           *SubBar
	renderedLines int
	now           func() time.Time
	widthFunc     func() int
}

func New(out io.Writer, total int64, label string) *Bar {
	nowFn := time.Now
	started := nowFn()
	b := &Bar{
		out:      out,
		total:    total,
		label:    label,
		stop:     make(chan struct{}),
		stopped:  make(chan struct{}),
		started:  started,
		lastDone: -1,
		tracker:  newRateTracker(started),
		now:      nowFn,
	}
	b.widthFunc = func() int { return terminalWidth(out) }
	if f, ok := out.(*os.File); ok {
		if st, err := f.Stat(); err == nil && st.Mode()&os.ModeCharDevice != 0 {
			b.interactive = true
		}
	}
	go b.loop()
	return b
}

func (b *Bar) Add(n int64) {
	if b == nil {
		return
	}
	b.done.Add(n)
}

func (b *Bar) AddCompleted(n int64) {
	if b == nil {
		return
	}
	b.done.Add(n)
	b.rateBase.Add(n)
}

func (b *Bar) Done() int64 {
	if b == nil {
		return 0
	}
	return b.done.Load()
}

func (b *Bar) SetDone(n int64) {
	if b == nil {
		return
	}
	b.done.Store(n)
	b.rateBase.Store(n)
}

func (b *Bar) SetLabel(label string) {
	if b == nil {
		return
	}
	b.labelMu.Lock()
	b.label = label
	b.labelMu.Unlock()
	b.labelVersion.Add(1)
}

// StartSub attaches a secondary progress bar beneath b, replacing any existing
// sub-bar. Call Finish on the returned SubBar (or ClearSub on b) when the
// subtask completes.
func (b *Bar) StartSub(total int64, label string) *SubBar {
	if b == nil {
		return nil
	}
	b.renderMu.Lock()
	started := b.now()
	s := &SubBar{
		parent:  b,
		total:   total,
		label:   label,
		started: started,
		tracker: newRateTracker(started),
	}
	b.sub = s
	b.renderMu.Unlock()
	return s
}

// ClearSub detaches the active sub-bar, if any, and cleans up the second
// terminal line on interactive outputs.
func (b *Bar) ClearSub() {
	if b == nil {
		return
	}
	b.clearSubIf(nil)
}

func (b *Bar) clearSubIf(target *SubBar) {
	b.renderMu.Lock()
	defer b.renderMu.Unlock()
	if target != nil && b.sub != target {
		return
	}
	b.sub = nil
	if b.interactive && b.renderedLines == 2 {
		fmt.Fprint(b.out, "\r\x1b[2K\x1b[1A")
		b.renderedLines = 1
	}
}

func (b *Bar) Finish() {
	if b == nil {
		return
	}
	b.once.Do(func() {
		close(b.stop)
		<-b.stopped
	})
}

func (b *Bar) Logf(format string, args ...any) {
	if b == nil {
		return
	}
	b.renderMu.Lock()
	defer b.renderMu.Unlock()
	if b.interactive {
		switch b.renderedLines {
		case 2:
			fmt.Fprint(b.out, "\r\x1b[2K\x1b[1A\r\x1b[2K")
		case 1:
			fmt.Fprint(b.out, "\r\x1b[2K")
		}
		b.renderedLines = 0
	}
	fmt.Fprintf(b.out, format, args...)
}

func (b *Bar) loop() {
	defer close(b.stopped)
	interval := time.Second
	if b.interactive {
		interval = 120 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	b.render(false)
	for {
		select {
		case <-ticker.C:
			b.render(false)
		case <-b.stop:
			b.render(true)
			return
		}
	}
}

func (b *Bar) render(final bool) {
	b.renderMu.Lock()
	defer b.renderMu.Unlock()

	now := b.now()
	done := b.done.Load()
	version := b.labelVersion.Load()
	if !b.interactive && !final && done == b.lastDone && version == b.lastVersion {
		return
	}
	if !b.interactive && final && done == b.lastDone && version == b.lastVersion && b.lastDone >= 0 {
		return
	}
	b.lastDone = done
	b.lastVersion = version

	displayDone := done
	if b.total > 0 && displayDone > b.total {
		displayDone = b.total
	}
	b.labelMu.RLock()
	label := b.label
	b.labelMu.RUnlock()

	transferred := displayDone - b.rateBase.Load()
	if transferred < 0 {
		transferred = 0
	}
	recentRate, etaRate := b.tracker.update(now, transferred)
	elapsed := now.Sub(b.started)
	displayRate := recentRate
	if final && elapsed > 0 && transferred > 0 {
		displayRate = float64(transferred) / elapsed.Seconds()
	}

	if !b.interactive {
		line := formatNonInteractiveLine(label, displayDone, b.total, displayRate, etaRate, elapsed, final)
		if final || displayDone > 0 {
			fmt.Fprintln(b.out, line)
		}
		return
	}

	cols := 100
	if b.widthFunc != nil {
		if w := b.widthFunc(); w > 0 {
			cols = w
		}
	}

	sub := b.sub
	if sub != nil && !final {
		line1 := formatInteractiveLine(label, displayDone, b.total, displayRate, etaRate, elapsed, "", b.tracker.tick, cols, false)

		subDone := sub.done.Load()
		if sub.total > 0 && subDone > sub.total {
			subDone = sub.total
		}
		sub.labelMu.RLock()
		subLabel := sub.label
		sub.labelMu.RUnlock()
		subTransferred := subDone - sub.rateBase.Load()
		if subTransferred < 0 {
			subTransferred = 0
		}
		subRecent, subETA := sub.tracker.update(now, subTransferred)
		subElapsed := now.Sub(sub.started)
		sparkWidth := 8
		if cols < 90 {
			sparkWidth = 6
		}
		if cols < 72 {
			sparkWidth = 0
		}
		spark := sub.tracker.sparkline(sparkWidth)
		line2 := formatInteractiveLine(subLabel, subDone, sub.total, subRecent, subETA, subElapsed, spark, sub.tracker.tick, cols, false)

		if b.renderedLines == 2 {
			fmt.Fprintf(b.out, "\x1b[1A\r\x1b[2K%s\n\r\x1b[2K%s", line1, line2)
		} else {
			fmt.Fprintf(b.out, "\r\x1b[2K%s\n\r\x1b[2K%s", line1, line2)
		}
		b.renderedLines = 2
		return
	}

	if b.renderedLines == 2 {
		fmt.Fprint(b.out, "\r\x1b[2K\x1b[1A")
		b.renderedLines = 1
	}

	spark := ""
	if !final {
		sparkWidth := 8
		if cols < 90 {
			sparkWidth = 6
		}
		if cols < 72 {
			sparkWidth = 0
		}
		spark = b.tracker.sparkline(sparkWidth)
	}
	line := formatInteractiveLine(label, displayDone, b.total, displayRate, etaRate, elapsed, spark, b.tracker.tick, cols, final)
	fmt.Fprintf(b.out, "\r\x1b[2K%s", line)
	if final {
		fmt.Fprintln(b.out)
		b.renderedLines = 0
	} else {
		b.renderedLines = 1
	}
}

func formatTimeField(done, total int64, etaRate float64, elapsed time.Duration, final bool) string {
	if final {
		return "in " + FormatDuration(elapsed)
	}
	if total <= 0 {
		return FormatDuration(elapsed)
	}
	if done >= total {
		return "ETA 0s"
	}
	if etaRate <= 0 {
		return "ETA --"
	}
	remaining := float64(total - done)
	secs := math.Ceil(remaining / etaRate)
	if secs < 1 {
		secs = 1
	}
	return "ETA " + FormatDuration(time.Duration(secs)*time.Second)
}

func formatNonInteractiveLine(label string, done, total int64, rate, etaRate float64, elapsed time.Duration, final bool) string {
	timeField := formatTimeField(done, total, etaRate, elapsed, final)
	if total > 0 {
		pct := float64(done) * 100 / float64(total)
		return fmt.Sprintf("%s: %6.2f%% %s/%s %s/s %s", label, pct, formatBytes(done), formatBytes(total), formatBytes(int64(rate)), timeField)
	}
	return fmt.Sprintf("%s: %s %s/s %s", label, formatBytes(done), formatBytes(int64(rate)), timeField)
}

func formatInteractiveLine(label string, done, total int64, rate, etaRate float64, elapsed time.Duration, spark string, tick, cols int, final bool) string {
	maxWidth := cols - 1
	if maxWidth < 32 {
		maxWidth = 32
	}
	timeField := formatTimeField(done, total, etaRate, elapsed, final)
	rateStr := formatBytes(int64(rate)) + "/s"

	if total <= 0 {
		spin := string(spinnerRunes[tick%len(spinnerRunes)])
		if final {
			spin = "✓"
		}
		tail := fmt.Sprintf("%s %s", formatBytes(done), rateStr)
		if spark != "" {
			tail += " " + spark
		}
		tail += " " + timeField
		labelWidth := maxWidth - runeLen(tail) - 3
		if labelWidth < 8 {
			labelWidth = 8
		}
		if labelWidth > 32 {
			labelWidth = 32
		}
		line := fmt.Sprintf("%s %s %s", spin, formatLabel(label, labelWidth), tail)
		return clampRunes(line, maxWidth)
	}

	pct := float64(done) * 100 / float64(total)
	pctStr := fmt.Sprintf("%6.2f%%", pct)
	bytesStr := fmt.Sprintf("%s/%s", formatBytes(done), formatBytes(total))

	buildRight := func(sp string, includeBytes bool) string {
		parts := []string{pctStr}
		if includeBytes {
			parts = append(parts, bytesStr)
		}
		parts = append(parts, rateStr)
		if sp != "" {
			parts = append(parts, sp)
		}
		parts = append(parts, timeField)
		return strings.Join(parts, " ")
	}

	includeBytes := true
	right := buildRight(spark, includeBytes)
	// Budget remaining for "<label> [<bar>] "
	rem := maxWidth - runeLen(right) - 4 // spaces + brackets
	if rem < 18 && spark != "" {
		spark = ""
		right = buildRight("", includeBytes)
		rem = maxWidth - runeLen(right) - 4
	}
	if rem < 14 {
		includeBytes = false
		right = buildRight("", includeBytes)
		rem = maxWidth - runeLen(right) - 4
	}

	barWidth := 20
	labelWidth := 24
	switch {
	case rem >= 54:
		barWidth = 24
		labelWidth = minInt(32, rem-barWidth)
	case rem >= 34:
		barWidth = 18
		labelWidth = rem - barWidth
	case rem >= 22:
		barWidth = 12
		labelWidth = rem - barWidth
	case rem >= 14:
		barWidth = 8
		labelWidth = rem - barWidth
	default:
		barWidth = 6
		labelWidth = maxInt(6, rem-barWidth)
	}

	filled := int(pct * float64(barWidth) / 100)
	if filled < 0 {
		filled = 0
	}
	if filled > barWidth {
		filled = barWidth
	}
	line := fmt.Sprintf("%s [%s%s] %s",
		formatLabel(label, labelWidth),
		strings.Repeat("█", filled),
		strings.Repeat("░", barWidth-filled),
		right,
	)
	return clampRunes(line, maxWidth)
}

func formatLabel(label string, width int) string {
	if width <= 0 {
		return ""
	}
	runes := []rune(label)
	if len(runes) <= width {
		return label + strings.Repeat(" ", width-len(runes))
	}
	if width <= 3 {
		return string(runes[:width])
	}
	// Middle-truncate so both the verb/prefix and filename suffix stay visible.
	left := (width - 1) / 2
	right := width - 1 - left
	return string(runes[:left]) + "…" + string(runes[len(runes)-right:])
}

func clampRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

func runeLen(s string) int { return len([]rune(s)) }

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// FormatDuration renders a duration in a compact, fixed-feel form suitable for
// progress bars (e.g., "0s", "45s", "3m12s", "1h24m", "2d03h").
func FormatDuration(d time.Duration) string {
	if d <= 0 {
		return "0s"
	}
	secs := int64(math.Round(d.Seconds()))
	if secs <= 0 {
		return "0s"
	}
	if secs < 60 {
		return fmt.Sprintf("%ds", secs)
	}
	if secs < 3600 {
		return fmt.Sprintf("%dm%02ds", secs/60, secs%60)
	}
	if secs < 86400 {
		return fmt.Sprintf("%dh%02dm", secs/3600, (secs%3600)/60)
	}
	days := secs / 86400
	if days > 99 {
		return ">99d"
	}
	return fmt.Sprintf("%dd%02dh", days, (secs%86400)/3600)
}

func formatBytes(n int64) string {
	if n < 0 {
		n = 0
	}
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit && exp < 5; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

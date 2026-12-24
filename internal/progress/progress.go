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
	speedWindow     = 2 * time.Second
	etaWindow       = 6 * time.Second
	minRateWindow   = 150 * time.Millisecond
	sparkStep       = 500 * time.Millisecond
	sparkHistory    = 10
	stallShowAfter  = 3 * time.Second
	titleMinRefresh = 500 * time.Millisecond
)

const (
	ansiReset  = "\x1b[0m"
	ansiDim    = "\x1b[2m"
	ansiRed    = "\x1b[31m"
	ansiGreen  = "\x1b[32m"
	ansiYellow = "\x1b[33m"
	ansiBlue   = "\x1b[34m"
	ansiCyan   = "\x1b[36m"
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

// ConnTracker records live concurrent transfer session counts (active,
// retrying, total planned sessions) and cumulative retry history for dynamic
// status display.
type ConnTracker interface {
	SetConnTotal(n int64)
	AddActiveConn(delta int64)
	AddRetryingConn(delta int64)
	RecordRetry()
}

// SegmentTracker records per-segment progress for multipart downloads so the
// progress bar can render each parallel range individually.
type SegmentTracker interface {
	InitSegments(totals, done []int64)
	SetSegmentDone(index int, done int64)
	SetStallTimeout(d time.Duration)
}

type connState struct {
	total        atomic.Int64
	active       atomic.Int64
	retrying     atomic.Int64
	retried      atomic.Int64
	lastFailNano atomic.Int64
}

func (c *connState) setTotal(n int64) {
	if n < 0 {
		n = 0
	}
	c.total.Store(n)
}

func (c *connState) addActive(delta int64)   { c.active.Add(delta) }
func (c *connState) addRetrying(delta int64) { c.retrying.Add(delta) }

func (c *connState) recordRetry(now time.Time) {
	c.retried.Add(1)
	c.lastFailNano.Store(now.UnixNano())
}

func (c *connState) badge(now time.Time, final bool) (text string, warn bool, dim bool) {
	if final {
		return "", false, false
	}
	total := c.total.Load()
	active := c.active.Load()
	if active < 0 {
		active = 0
	}
	retrying := c.retrying.Load()
	retried := c.retried.Load()
	var sinceFail time.Duration
	hasFail := false
	if ts := c.lastFailNano.Load(); ts > 0 {
		sinceFail = now.Sub(time.Unix(0, ts))
		if sinceFail < 0 {
			sinceFail = 0
		}
		hasFail = true
	}

	if total <= 0 {
		if retried <= 0 {
			return "", false, false
		}
		if hasFail {
			recent := sinceFail < time.Minute
			return fmt.Sprintf("retried %d (%s ago)", retried, FormatDuration(sinceFail)), recent, !recent
		}
		return fmt.Sprintf("retried %d", retried), false, true
	}

	base := fmt.Sprintf("%d/%dc", active, total)
	switch {
	case retrying > 0:
		rPart := fmt.Sprintf("↻%d", retrying)
		if retried > retrying {
			rPart = fmt.Sprintf("↻%d/%d", retrying, retried)
		}
		if hasFail {
			return fmt.Sprintf("%s %s (%s)", base, rPart, FormatDuration(sinceFail)), true, false
		}
		return fmt.Sprintf("%s %s", base, rPart), true, false
	case retried > 0:
		recent := hasFail && sinceFail < time.Minute
		if hasFail {
			return fmt.Sprintf("%s ↻%d (%s)", base, retried, FormatDuration(sinceFail)), recent, !recent
		}
		return fmt.Sprintf("%s ↻%d", base, retried), false, true
	default:
		return base, false, false
	}
}

type segSlot struct {
	total int64
	done  atomic.Int64
}

type segSnapshot struct {
	done  int64
	total int64
}

type segmentState struct {
	mu    sync.RWMutex
	slots []*segSlot
}

func (s *segmentState) init(totals, done []int64) {
	slots := make([]*segSlot, len(totals))
	for i, tot := range totals {
		slot := &segSlot{total: tot}
		if i < len(done) && done[i] > 0 {
			slot.done.Store(done[i])
		}
		slots[i] = slot
	}
	s.mu.Lock()
	s.slots = slots
	s.mu.Unlock()
}

func (s *segmentState) setDone(index int, done int64) {
	s.mu.RLock()
	var slot *segSlot
	if index >= 0 && index < len(s.slots) {
		slot = s.slots[index]
	}
	s.mu.RUnlock()
	if slot != nil {
		if done < 0 {
			done = 0
		}
		slot.done.Store(done)
	}
}

func (s *segmentState) snapshot() []segSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.slots) <= 1 {
		return nil
	}
	out := make([]segSnapshot, len(s.slots))
	for i, slot := range s.slots {
		out[i] = segSnapshot{done: slot.done.Load(), total: slot.total}
	}
	return out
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

// rateTracker computes sliding-window throughput, smoothed ETA rate, idle/stall
// duration, and a rolling sparkline of recent traffic buckets. Owned by renderMu.
type rateTracker struct {
	started          time.Time
	lastProgressTime time.Time
	lastTransferred  int64
	samples          []rateSample
	sparkBuckets     []float64
	sparkLastTime    time.Time
	sparkLastBytes   int64
	lastRate         float64
	tick             int
}

func newRateTracker(started time.Time) rateTracker {
	return rateTracker{
		started:          started,
		lastProgressTime: started,
		samples:          []rateSample{{t: started, bytes: 0}},
		sparkLastTime:    started,
	}
}

// update records cumulative transferred bytes (excluding cached/resumed bytes)
// at time now, returning recent speed (bytes/sec), smoother ETA speed
// (bytes/sec), and time elapsed since the last forward byte progress.
func (rt *rateTracker) update(now time.Time, transferred int64) (recentRate, etaRate float64, idle time.Duration) {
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
		rt.lastProgressTime = now
		rt.lastTransferred = transferred
		rt.lastRate = 0
		return 0, 0, 0
	}

	if transferred > rt.lastTransferred {
		rt.lastTransferred = transferred
		rt.lastProgressTime = now
	}
	idle = now.Sub(rt.lastProgressTime)
	if idle < 0 {
		idle = 0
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

	return recentRate, etaRate, idle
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
		if dt <= 0 || transferred <= 0 {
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
	conns        connState
	segments     segmentState
	stallTimeout atomic.Int64 // nanoseconds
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

func (s *SubBar) SetConnTotal(n int64) {
	if s == nil {
		return
	}
	s.conns.setTotal(n)
}

func (s *SubBar) AddActiveConn(delta int64) {
	if s == nil {
		return
	}
	s.conns.addActive(delta)
}

func (s *SubBar) AddRetryingConn(delta int64) {
	if s == nil {
		return
	}
	s.conns.addRetrying(delta)
}

func (s *SubBar) RecordRetry() {
	if s == nil {
		return
	}
	now := time.Now()
	if s.parent != nil && s.parent.now != nil {
		now = s.parent.now()
	}
	s.conns.recordRetry(now)
}

func (s *SubBar) InitSegments(totals, done []int64) {
	if s == nil {
		return
	}
	s.segments.init(totals, done)
}

func (s *SubBar) SetSegmentDone(index int, done int64) {
	if s == nil {
		return
	}
	s.segments.setDone(index, done)
}

func (s *SubBar) SetStallTimeout(d time.Duration) {
	if s == nil {
		return
	}
	s.stallTimeout.Store(int64(d))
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
	conns         connState
	segments      segmentState
	stallTimeout  atomic.Int64 // nanoseconds
	labelMu       sync.RWMutex
	renderMu      sync.Mutex
	label         string
	labelVersion  atomic.Int64
	interactive   bool
	color         bool
	titleEnabled  bool
	lastTitleAt   time.Time
	titleSet      bool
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
			dumb := strings.EqualFold(os.Getenv("TERM"), "dumb")
			if !dumb && os.Getenv("NO_COLOR") == "" {
				b.color = true
			}
			if !dumb && os.Getenv("HFTOOLS_NO_TITLE") == "" {
				b.titleEnabled = true
			}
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

func (b *Bar) SetConnTotal(n int64) {
	if b == nil {
		return
	}
	b.conns.setTotal(n)
}

func (b *Bar) AddActiveConn(delta int64) {
	if b == nil {
		return
	}
	b.conns.addActive(delta)
}

func (b *Bar) AddRetryingConn(delta int64) {
	if b == nil {
		return
	}
	b.conns.addRetrying(delta)
}

func (b *Bar) RecordRetry() {
	if b == nil {
		return
	}
	now := time.Now()
	if b.now != nil {
		now = b.now()
	}
	b.conns.recordRetry(now)
}

func (b *Bar) InitSegments(totals, done []int64) {
	if b == nil {
		return
	}
	b.segments.init(totals, done)
}

func (b *Bar) SetSegmentDone(index int, done int64) {
	if b == nil {
		return
	}
	b.segments.setDone(index, done)
}

func (b *Bar) SetStallTimeout(d time.Duration) {
	if b == nil {
		return
	}
	b.stallTimeout.Store(int64(d))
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

type lineSpec struct {
	label        string
	done         int64
	total        int64
	rate         float64
	etaRate      float64
	elapsed      time.Duration
	idle         time.Duration
	stallTimeout time.Duration
	connBadge    string
	connWarn     bool
	connDim      bool
	spark        string
	segments     []segSnapshot
	tick         int
	final        bool
	color        bool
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
	recentRate, etaRate, idle := b.tracker.update(now, transferred)
	elapsed := now.Sub(b.started)
	displayRate := recentRate
	if final && elapsed > 0 && transferred > 0 {
		displayRate = float64(transferred) / elapsed.Seconds()
	}
	connBadge, connWarn, connDim := b.conns.badge(now, final)
	stallTimeout := time.Duration(b.stallTimeout.Load())

	if !b.interactive {
		line := formatNonInteractiveLine(label, displayDone, b.total, displayRate, etaRate, elapsed, idle, stallTimeout, connBadge, final)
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

	sparkWidth := 8
	if cols < 90 {
		sparkWidth = 6
	}
	if cols < 72 {
		sparkWidth = 0
	}

	sub := b.sub
	if sub != nil && !final {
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
		subRecent, subETA, subIdle := sub.tracker.update(now, subTransferred)
		subElapsed := now.Sub(sub.started)
		subConn, subWarn, subDim := sub.conns.badge(now, false)
		subStall := time.Duration(sub.stallTimeout.Load())
		spark := sub.tracker.sparkline(sparkWidth)

		spec1 := lineSpec{
			label: label, done: displayDone, total: b.total,
			rate: displayRate, etaRate: etaRate, elapsed: elapsed,
			idle: idle, stallTimeout: stallTimeout,
			connBadge: connBadge, connWarn: connWarn, connDim: connDim,
			segments: b.segments.snapshot(), tick: b.tracker.tick, color: b.color,
		}
		spec2 := lineSpec{
			label: subLabel, done: subDone, total: sub.total,
			rate: subRecent, etaRate: subETA, elapsed: subElapsed,
			idle: subIdle, stallTimeout: subStall,
			connBadge: subConn, connWarn: subWarn, connDim: subDim,
			spark: spark, segments: sub.segments.snapshot(), tick: sub.tracker.tick, color: b.color,
		}

		line1, line2 := formatTwoInteractiveLines(spec1, spec2, cols)
		titleSeq := b.maybeTitleSeq(now, spec1, &spec2, false)
		if b.renderedLines == 2 {
			fmt.Fprintf(b.out, "%s\x1b[1A\r\x1b[2K%s\n\r\x1b[2K%s", titleSeq, line1, line2)
		} else {
			fmt.Fprintf(b.out, "%s\r\x1b[2K%s\n\r\x1b[2K%s", titleSeq, line1, line2)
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
		spark = b.tracker.sparkline(sparkWidth)
	}
	spec := lineSpec{
		label: label, done: displayDone, total: b.total,
		rate: displayRate, etaRate: etaRate, elapsed: elapsed,
		idle: idle, stallTimeout: stallTimeout,
		connBadge: connBadge, connWarn: connWarn, connDim: connDim,
		spark: spark, segments: b.segments.snapshot(), tick: b.tracker.tick,
		final: final, color: b.color,
	}
	line := formatInteractiveSpec(spec, cols, 0, 0)
	titleSeq := b.maybeTitleSeq(now, spec, nil, final)
	fmt.Fprintf(b.out, "%s\r\x1b[2K%s", titleSeq, line)
	if final {
		fmt.Fprintln(b.out)
		b.renderedLines = 0
	} else {
		b.renderedLines = 1
	}
}

func (b *Bar) maybeTitleSeq(now time.Time, overall lineSpec, sub *lineSpec, final bool) string {
	if !b.titleEnabled {
		return ""
	}
	if final {
		if !b.titleSet {
			return ""
		}
		b.titleSet = false
		return "\x1b]0;\x07"
	}
	if b.titleSet && now.Sub(b.lastTitleAt) < titleMinRefresh {
		return ""
	}
	b.lastTitleAt = now
	b.titleSet = true

	rate := overall.rate
	if sub != nil && sub.rate > 0 {
		rate = sub.rate
	}
	timeText, _, _ := formatTimeField(overall.done, overall.total, overall.rate, overall.etaRate, overall.elapsed, overall.idle, overall.stallTimeout, false)
	if sub != nil {
		if subTime, stalled, _ := formatTimeField(sub.done, sub.total, sub.rate, sub.etaRate, sub.elapsed, sub.idle, sub.stallTimeout, false); stalled {
			timeText = subTime
		}
	}
	var title string
	if overall.total > 0 {
		pct := float64(overall.done) * 100 / float64(overall.total)
		title = fmt.Sprintf("hftools %.0f%% • %s/s • %s", pct, formatBytes(int64(rate)), timeText)
	} else {
		title = fmt.Sprintf("hftools %s • %s/s", formatBytes(overall.done), formatBytes(int64(rate)))
	}
	return "\x1b]0;" + title + "\x07"
}

func formatTimeField(done, total int64, rate, etaRate float64, elapsed, idle, stallTimeout time.Duration, final bool) (text string, stalled bool, severe bool) {
	if final {
		return "in " + FormatDuration(elapsed), false, false
	}
	if total <= 0 {
		return FormatDuration(elapsed), false, false
	}
	if done >= total {
		return "ETA 0s", false, false
	}
	if rate <= 0 && idle >= stallShowAfter {
		if stallTimeout > 0 {
			sev := idle >= (stallTimeout*3)/4
			return fmt.Sprintf("stall %s/%s", FormatDuration(idle), FormatDuration(stallTimeout)), true, sev
		}
		return "stall " + FormatDuration(idle), true, false
	}
	if etaRate <= 0 {
		return "ETA --", false, false
	}
	remaining := float64(total - done)
	secs := math.Ceil(remaining / etaRate)
	if secs < 1 {
		secs = 1
	}
	return "ETA " + FormatDuration(time.Duration(secs)*time.Second), false, false
}

func formatNonInteractiveLine(label string, done, total int64, rate, etaRate float64, elapsed, idle, stallTimeout time.Duration, connBadge string, final bool) string {
	timeField, _, _ := formatTimeField(done, total, rate, etaRate, elapsed, idle, stallTimeout, final)
	connPart := ""
	if connBadge != "" {
		connPart = " " + connBadge
	}
	if total > 0 {
		pct := float64(done) * 100 / float64(total)
		return fmt.Sprintf("%s: %6.2f%% %s/%s%s %s/s %s", label, pct, formatBytes(done), formatBytes(total), connPart, formatBytes(int64(rate)), timeField)
	}
	return fmt.Sprintf("%s: %s%s %s/s %s", label, formatBytes(done), connPart, formatBytes(int64(rate)), timeField)
}

// formatTwoInteractiveLines renders both lines using a synchronized labelWidth
// and barWidth whenever both lines have known totals, so their progress bars
// align vertically while giving long filenames the full available terminal width.
func formatTwoInteractiveLines(s1, s2 lineSpec, cols int) (string, string) {
	if s1.total <= 0 || s2.total <= 0 {
		return formatInteractiveSpec(s1, cols, 0, 0), formatInteractiveSpec(s2, cols, 0, 0)
	}
	maxWidth := cols - 1
	if maxWidth < 32 {
		maxWidth = 32
	}
	r1 := buildRightParts(s1, maxWidth)
	r2 := buildRightParts(s2, maxWidth)
	rem1 := maxWidth - runeLen(r1.plain) - 4
	rem2 := maxWidth - runeLen(r2.plain) - 4
	rem := minInt(rem1, rem2)
	needed := maxInt(runeLen(s1.label), runeLen(s2.label))
	labelWidth, barWidth := allocateLabelAndBar(rem, needed)
	return renderDeterminateSpec(s1, r1, labelWidth, barWidth, maxWidth),
		renderDeterminateSpec(s2, r2, labelWidth, barWidth, maxWidth)
}

func formatInteractiveLine(label string, done, total int64, rate, etaRate float64, elapsed time.Duration, connBadge, spark string, tick, cols int, final bool) string {
	return formatInteractiveSpec(lineSpec{
		label: label, done: done, total: total,
		rate: rate, etaRate: etaRate, elapsed: elapsed,
		connBadge: connBadge, spark: spark, tick: tick, final: final,
	}, cols, 0, 0)
}

func formatInteractiveSpec(s lineSpec, cols, forcedLabelWidth, forcedBarWidth int) string {
	maxWidth := cols - 1
	if maxWidth < 32 {
		maxWidth = 32
	}
	if s.total <= 0 {
		return renderIndeterminateSpec(s, maxWidth)
	}
	right := buildRightParts(s, maxWidth)
	rem := maxWidth - runeLen(right.plain) - 4
	labelWidth, barWidth := forcedLabelWidth, forcedBarWidth
	if labelWidth <= 0 || barWidth <= 0 {
		labelWidth, barWidth = allocateLabelAndBar(rem, runeLen(s.label))
	}
	return renderDeterminateSpec(s, right, labelWidth, barWidth, maxWidth)
}

type rightParts struct {
	plain   string
	colored string
}

func buildRightParts(s lineSpec, maxWidth int) rightParts {
	pct := float64(s.done) * 100 / float64(s.total)
	pctStr := fmt.Sprintf("%6.2f%%", pct)
	bytesStr := fmt.Sprintf("%s/%s", formatBytes(s.done), formatBytes(s.total))
	rateStr := formatBytes(int64(s.rate)) + "/s"
	timeStr, stalled, severe := formatTimeField(s.done, s.total, s.rate, s.etaRate, s.elapsed, s.idle, s.stallTimeout, s.final)

	assemble := func(conn, sp string, includeBytes bool) rightParts {
		plainParts := []string{pctStr}
		colorParts := []string{pctStr}
		if includeBytes {
			plainParts = append(plainParts, bytesStr)
			colorParts = append(colorParts, bytesStr)
		}
		if conn != "" {
			plainParts = append(plainParts, conn)
			if s.color {
				c := ansiGreen
				switch {
				case s.connWarn:
					c = ansiYellow
				case s.connDim:
					c = ansiDim
				}
				colorParts = append(colorParts, c+conn+ansiReset)
			} else {
				colorParts = append(colorParts, conn)
			}
		}
		plainParts = append(plainParts, rateStr)
		colorParts = append(colorParts, rateStr)
		if sp != "" {
			plainParts = append(plainParts, sp)
			if s.color {
				colorParts = append(colorParts, colorizeSpark(sp))
			} else {
				colorParts = append(colorParts, sp)
			}
		}
		plainParts = append(plainParts, timeStr)
		if s.color {
			switch {
			case s.final:
				colorParts = append(colorParts, ansiGreen+timeStr+ansiReset)
			case severe:
				colorParts = append(colorParts, ansiRed+timeStr+ansiReset)
			case stalled:
				colorParts = append(colorParts, ansiYellow+timeStr+ansiReset)
			default:
				colorParts = append(colorParts, timeStr)
			}
		} else {
			colorParts = append(colorParts, timeStr)
		}
		return rightParts{
			plain:   strings.Join(plainParts, " "),
			colored: strings.Join(colorParts, " "),
		}
	}

	spark := s.spark
	conn := s.connBadge
	includeBytes := true
	rp := assemble(conn, spark, includeBytes)
	rem := maxWidth - runeLen(rp.plain) - 4
	if rem < 18 && spark != "" {
		spark = ""
		rp = assemble(conn, "", includeBytes)
		rem = maxWidth - runeLen(rp.plain) - 4
	}
	if rem < 16 && conn != "" {
		conn = ""
		rp = assemble("", "", includeBytes)
		rem = maxWidth - runeLen(rp.plain) - 4
	}
	if rem < 14 {
		includeBytes = false
		rp = assemble("", "", includeBytes)
	}
	return rp
}

// allocateLabelAndBar uses all available horizontal width so long filenames
// stay untruncated on wide terminals and progress bars expand smoothly up to 36
// columns while keeping narrow terminals readable.
func allocateLabelAndBar(rem, neededLabel int) (labelWidth, barWidth int) {
	if rem <= 12 {
		return maxInt(6, rem-6), 6
	}
	const (
		minBar       = 16
		preferredBar = 28
		maxBar       = 36
	)
	switch {
	case rem < 22:
		barWidth = 8
		labelWidth = maxInt(6, rem-barWidth)
	case rem < 32:
		barWidth = 12
		labelWidth = rem - barWidth
	case neededLabel+preferredBar <= rem:
		// Plenty of room: never truncate the label, keep a stable floor so short
		// labels do not jitter, and let the bar grow nicely up to maxBar.
		floor := minInt(20, rem-preferredBar)
		labelWidth = maxInt(neededLabel, floor)
		barWidth = minInt(maxBar, rem-labelWidth)
	case neededLabel+minBar <= rem:
		// Fit the full label untruncated by flexing the bar between minBar and preferredBar.
		labelWidth = neededLabel
		barWidth = rem - labelWidth
	default:
		// Very long label relative to terminal width: preserve minBar and give
		// the rest to the middle-truncated label.
		barWidth = minBar
		labelWidth = rem - barWidth
	}
	return labelWidth, barWidth
}

func renderDeterminateSpec(s lineSpec, right rightParts, labelWidth, barWidth, maxWidth int) string {
	lbl := formatLabel(s.label, labelWidth)
	plainBar := renderBarCells(s.done, s.total, s.segments, barWidth)
	plainLine := fmt.Sprintf("%s [%s] %s", lbl, plainBar, right.plain)
	if runeLen(plainLine) > maxWidth {
		return clampRunes(plainLine, maxWidth)
	}
	if !s.color {
		return plainLine
	}
	coloredBar := colorizeBar(plainBar, barFillColor(s))
	return fmt.Sprintf("%s %s[%s%s%s]%s %s", lbl, ansiDim, ansiReset, coloredBar, ansiDim, ansiReset, right.colored)
}

func renderIndeterminateSpec(s lineSpec, maxWidth int) string {
	spin := string(spinnerRunes[s.tick%len(spinnerRunes)])
	if s.final {
		spin = "✓"
	}
	timeStr, _, _ := formatTimeField(s.done, 0, s.rate, s.etaRate, s.elapsed, s.idle, s.stallTimeout, s.final)
	rateStr := formatBytes(int64(s.rate)) + "/s"
	parts := []string{formatBytes(s.done)}
	if s.connBadge != "" {
		parts = append(parts, s.connBadge)
	}
	parts = append(parts, rateStr)
	if s.spark != "" {
		parts = append(parts, s.spark)
	}
	parts = append(parts, timeStr)
	tail := strings.Join(parts, " ")
	avail := maxWidth - runeLen(tail) - 3
	labelWidth := minInt(maxInt(runeLen(s.label), 16), maxInt(8, avail))
	plainLine := fmt.Sprintf("%s %s %s", spin, formatLabel(s.label, labelWidth), tail)
	return clampRunes(plainLine, maxWidth)
}

func renderBarCells(done, total int64, segments []segSnapshot, width int) string {
	if width <= 0 {
		return ""
	}
	if len(segments) > 1 {
		// Render per-segment sub-bars separated by '│' when each segment has at
		// least 3 cells, or packed without separators when at least 2 cells.
		n := len(segments)
		if width >= n*3+(n-1) {
			return renderSegmentedCells(segments, width, true)
		}
		if width >= n*2 {
			return renderSegmentedCells(segments, width, false)
		}
	}
	pct := float64(done) / float64(total)
	if pct < 0 {
		pct = 0
	}
	if pct > 1 {
		pct = 1
	}
	filled := int(pct * float64(width))
	if filled > width {
		filled = width
	}
	return strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
}

func renderSegmentedCells(segments []segSnapshot, width int, sep bool) string {
	n := len(segments)
	avail := width
	if sep {
		avail -= n - 1
	}
	base := avail / n
	extra := avail % n
	var sb strings.Builder
	for i, seg := range segments {
		if sep && i > 0 {
			sb.WriteRune('│')
		}
		w := base
		if i < extra {
			w++
		}
		if w <= 0 {
			continue
		}
		var frac float64
		if seg.total > 0 {
			frac = float64(seg.done) / float64(seg.total)
		} else {
			frac = 1
		}
		if frac < 0 {
			frac = 0
		}
		if frac > 1 {
			frac = 1
		}
		exact := frac * float64(w)
		filled := int(math.Floor(exact))
		if seg.done >= seg.total && seg.total > 0 {
			filled = w
		}
		if filled > w {
			filled = w
		}
		sb.WriteString(strings.Repeat("█", filled))
		rem := w - filled
		if rem > 0 {
			if seg.done > 0 && exact-float64(filled) > 0.01 {
				sb.WriteRune('▒')
				rem--
			}
			sb.WriteString(strings.Repeat("░", rem))
		}
	}
	return sb.String()
}

func barFillColor(s lineSpec) string {
	if s.final || (s.total > 0 && s.done >= s.total) {
		return ansiGreen
	}
	if s.idle >= stallShowAfter && s.rate == 0 {
		return ansiYellow
	}
	lower := strings.ToLower(s.label)
	for _, prefix := range []string{"hash ", "scan ", "check ", "verify "} {
		if strings.HasPrefix(lower, prefix) || strings.Contains(lower, "] verify ") {
			return ansiBlue
		}
	}
	return ansiCyan
}

func colorizeBar(plain, fillColor string) string {
	var sb strings.Builder
	cur := ""
	setColor := func(c string) {
		if cur == c {
			return
		}
		if cur != "" {
			sb.WriteString(ansiReset)
		}
		if c != "" {
			sb.WriteString(c)
		}
		cur = c
	}
	for _, r := range plain {
		switch r {
		case '█', '▒':
			setColor(fillColor)
		case '░', '│':
			setColor(ansiDim)
		default:
			setColor("")
		}
		sb.WriteRune(r)
	}
	setColor("")
	return sb.String()
}

func colorizeSpark(plain string) string {
	var sb strings.Builder
	cur := ""
	setColor := func(c string) {
		if cur == c {
			return
		}
		if cur != "" {
			sb.WriteString(ansiReset)
		}
		if c != "" {
			sb.WriteString(c)
		}
		cur = c
	}
	for _, r := range plain {
		if r == '·' {
			setColor(ansiDim)
		} else {
			setColor(ansiCyan)
		}
		sb.WriteRune(r)
	}
	setColor("")
	return sb.String()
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

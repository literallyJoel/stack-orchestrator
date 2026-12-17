package stats

import (
	"slices"
	"sort"
	"sync"
	"time"
)

// The history keeps what the monitor samples in memory, in two tiers: every
// sample for the last fineWindow, then one averaged sample per coarseStep for
// HistoryWindow. At the monitor's 10 second interval that is 720 + 1440
// entries, whatever the number of stacks, and each entry holds the host and the
// containers of the one stack that was active then (at most maxContainers).
const (
	// HistoryWindow is how far back the history reaches.
	HistoryWindow = 24 * time.Hour
	fineWindow    = 2 * time.Hour
	coarseStep    = time.Minute
	// maxContainers bounds the containers kept per sample.
	maxContainers = 64
	// DefaultHistoryPoints and MaxHistoryPoints bound the points of a Series.
	DefaultHistoryPoints = 240
	MaxHistoryPoints     = 720
)

// Tick is one sample of the host and of the active stack's containers.
type Tick struct {
	Time time.Time
	// HostOK is false when the host could not be measured.
	HostOK     bool
	Host       Host
	StackID    string
	Containers []Container
}

// History is the monitor's rolling record of Ticks.
type History struct {
	interval  time.Duration
	fineCap   int
	coarseCap int

	mu     sync.Mutex
	fine   []Tick
	coarse []Tick
	// pending are the fine ticks of the minute not yet folded into coarse.
	pending []Tick
}

// NewHistory returns a history for samples taken every interval.
func NewHistory(interval time.Duration) *History {
	if interval <= 0 {
		interval = 10 * time.Second
	}
	return &History{interval: interval, fineCap: int(fineWindow / interval), coarseCap: int(HistoryWindow / coarseStep)}
}

// Add records a tick, which must be newer than the last.
func (h *History) Add(t Tick) {
	if len(t.Containers) > maxContainers {
		t.Containers = t.Containers[:maxContainers]
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if n := len(h.pending); n > 0 && bucketOf(h.pending[n-1].Time, coarseStep) != bucketOf(t.Time, coarseStep) {
		h.coarse = append(h.coarse, aggregate(h.pending, h.pending[n-1].StackID))
		if over := len(h.coarse) - h.coarseCap; over > 0 {
			h.coarse = slices.Delete(h.coarse, 0, over)
		}
		h.pending = h.pending[:0]
	}
	h.pending = append(h.pending, t)
	h.fine = append(h.fine, t)
	if over := len(h.fine) - h.fineCap; over > 0 {
		h.fine = slices.Delete(h.fine, 0, over)
	}
}

// Len is how many entries the history holds, which the tests bound.
func (h *History) Len() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.fine) + len(h.coarse) + len(h.pending)
}

func bucketOf(t time.Time, step time.Duration) int64 { return t.Unix() / int64(step.Seconds()) }

// Series is the history of the host and of one stack's containers as columns,
// so a graph can use it as it is. Every list in it, except Times' own, has one
// element per time; null is a time the thing was not measured.
type Series struct {
	StackID string `json:"stackId"`
	// IntervalSeconds is the spacing of the points.
	IntervalSeconds int `json:"intervalSeconds"`
	// Times are the points' times, as Unix seconds, oldest first.
	Times []int64    `json:"times"`
	Host  HostSeries `json:"host"`
	// HostMemoryTotalBytes and HostDiskTotalBytes are the latest totals, to
	// turn the used bytes into percentages.
	HostMemoryTotalBytes uint64            `json:"hostMemoryTotalBytes"`
	HostDiskTotalBytes   uint64            `json:"hostDiskTotalBytes"`
	Containers           []ContainerSeries `json:"containers"`
}

type HostSeries struct {
	// CPUPercent is of all CPUs.
	CPUPercent      []*float64 `json:"cpuPercent"`
	MemoryUsedBytes []*float64 `json:"memoryUsedBytes"`
	DiskUsedBytes   []*float64 `json:"diskUsedBytes"`
}

type ContainerSeries struct {
	Service   string `json:"service"`
	Container string `json:"container"`
	// CPUPercent is of one CPU.
	CPUPercent      []*float64 `json:"cpuPercent"`
	MemoryBytes     []*float64 `json:"memoryBytes"`
	NetworkInBytes  []*float64 `json:"networkInBytes"`
	NetworkOutBytes []*float64 `json:"networkOutBytes"`
	Restarts        []*float64 `json:"restarts"`
}

// Series returns the last window of the history of the stack's containers and
// the host, in at most maxPoints points: samples within a point are averaged,
// except the network and restart counters, which take the latest. A window of
// 0 or more than HistoryWindow means all of it; maxPoints of 0 means
// DefaultHistoryPoints.
func (h *History) Series(stackID string, window time.Duration, maxPoints int, now time.Time) Series {
	if window <= 0 || window > HistoryWindow {
		window = HistoryWindow
	}
	if maxPoints <= 0 {
		maxPoints = DefaultHistoryPoints
	}
	maxPoints = min(maxPoints, MaxHistoryPoints)

	h.mu.Lock()
	var source []Tick
	step := h.interval
	if window <= fineWindow {
		source = slices.Clone(h.fine)
	} else {
		source = slices.Clone(h.coarse)
		if len(h.pending) > 0 {
			source = append(source, aggregate(h.pending, h.pending[len(h.pending)-1].StackID))
		}
		step = coarseStep
	}
	h.mu.Unlock()

	from := now.Add(-window)
	i := sort.Search(len(source), func(i int) bool { return !source[i].Time.Before(from) })
	source = source[i:]

	// The points' spacing is the samples', or a multiple that fits maxPoints.
	if want := window / time.Duration(maxPoints); want > step {
		step = (want + step - 1) / step * step
	}
	return build(stackID, source, step)
}

// build groups ticks into points of step and lays them out as columns.
func build(stackID string, ticks []Tick, step time.Duration) Series {
	out := Series{StackID: stackID, IntervalSeconds: int(step.Seconds()), Containers: []ContainerSeries{}}
	points := make([]Tick, 0, min(len(ticks), MaxHistoryPoints))
	for len(ticks) > 0 {
		bucket := bucketOf(ticks[0].Time, step)
		n := 1
		for n < len(ticks) && bucketOf(ticks[n].Time, step) == bucket {
			n++
		}
		points = append(points, aggregate(ticks[:n], stackID))
		ticks = ticks[n:]
	}
	// Missing samples stay nil, including gaps before a container started
	// and after it stopped.
	n := len(points)
	out.Times = make([]int64, n)
	out.Host = HostSeries{
		CPUPercent:      make([]*float64, n),
		MemoryUsedBytes: make([]*float64, n),
		DiskUsedBytes:   make([]*float64, n),
	}
	index := map[string]int{}
	for p, t := range points {
		out.Times[p] = t.Time.Unix()
		if t.HostOK {
			out.Host.CPUPercent[p] = ptr(t.Host.CPUPercent)
			out.Host.MemoryUsedBytes[p] = ptr(float64(t.Host.MemoryUsedBytes))
			out.Host.DiskUsedBytes[p] = ptr(float64(t.Host.DiskUsedBytes))
			out.HostMemoryTotalBytes, out.HostDiskTotalBytes = t.Host.MemoryTotalBytes, t.Host.DiskTotalBytes
		}
		for _, c := range t.Containers {
			i, ok := index[c.Container]
			if !ok {
				i = len(out.Containers)
				index[c.Container] = i
				out.Containers = append(out.Containers, ContainerSeries{
					Service: c.Service, Container: c.Container,
					CPUPercent:      make([]*float64, n),
					MemoryBytes:     make([]*float64, n),
					NetworkInBytes:  make([]*float64, n),
					NetworkOutBytes: make([]*float64, n),
					Restarts:        make([]*float64, n),
				})
			}
			s := &out.Containers[i]
			s.CPUPercent[p] = ptr(c.CPUPercent)
			s.MemoryBytes[p] = ptr(float64(c.MemoryBytes))
			s.NetworkInBytes[p] = ptr(float64(c.NetworkInBytes))
			s.NetworkOutBytes[p] = ptr(float64(c.NetworkOutBytes))
			s.Restarts[p] = ptr(float64(c.Restarts))
		}
	}
	sort.SliceStable(out.Containers, func(a, b int) bool {
		if out.Containers[a].Service != out.Containers[b].Service {
			return out.Containers[a].Service < out.Containers[b].Service
		}
		return out.Containers[a].Container < out.Containers[b].Container
	})
	return out
}

func ptr(v float64) *float64 { return &v }

// aggregate merges ticks into one: the host averaged over those it was
// measured in, and the containers of stackID's ticks, each averaged, except for
// the counters (network, restarts), which take the latest value. Its time is
// the first tick's.
func aggregate(ticks []Tick, stackID string) Tick {
	if len(ticks) == 1 && ticks[0].StackID == stackID {
		return ticks[0]
	}
	out := Tick{Time: ticks[0].Time, StackID: stackID}
	var hostN float64
	for _, t := range ticks {
		if !t.HostOK {
			continue
		}
		hostN++
		out.Host.CPUPercent += t.Host.CPUPercent
		out.Host.MemoryUsedBytes += t.Host.MemoryUsedBytes
		out.Host.DiskUsedBytes += t.Host.DiskUsedBytes
		out.Host.MemoryTotalBytes, out.Host.DiskTotalBytes = t.Host.MemoryTotalBytes, t.Host.DiskTotalBytes
	}
	if hostN > 0 {
		out.HostOK = true
		out.Host.CPUPercent /= hostN
		out.Host.MemoryUsedBytes = uint64(float64(out.Host.MemoryUsedBytes) / hostN)
		out.Host.DiskUsedBytes = uint64(float64(out.Host.DiskUsedBytes) / hostN)
	}
	type sum struct {
		c Container
		n float64
		m float64
	}
	capacity := len(ticks[0].Containers)
	index := make(map[string]int, capacity)
	sums := make([]sum, 0, capacity)
	for _, t := range ticks {
		if t.StackID != stackID {
			continue
		}
		for _, c := range t.Containers {
			i, ok := index[c.Container]
			if !ok {
				i = len(sums)
				index[c.Container] = i
				sums = append(sums, sum{})
			}
			s := &sums[i]
			s.n++
			s.c.CPUPercent += c.CPUPercent
			s.m += float64(c.MemoryBytes)
			s.c.Service, s.c.Container = c.Service, c.Container
			s.c.MemoryLimitBytes = c.MemoryLimitBytes
			s.c.NetworkInBytes, s.c.NetworkOutBytes, s.c.Restarts = c.NetworkInBytes, c.NetworkOutBytes, c.Restarts
		}
	}
	out.Containers = make([]Container, len(sums))
	for i, s := range sums {
		s.c.CPUPercent /= s.n
		s.c.MemoryBytes = uint64(s.m / s.n)
		out.Containers[i] = s.c
	}
	return out
}

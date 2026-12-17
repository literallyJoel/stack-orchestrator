package stats

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// DiskUsage is what Docker uses on disk, as docker system df reports it. It
// is expensive to measure, so the monitor refreshes it slowly.
type DiskUsage struct {
	// Time is when it was measured.
	Time       time.Time `json:"time"`
	Images     DiskKind  `json:"images"`
	Containers DiskKind  `json:"containers"`
	Volumes    DiskKind  `json:"volumes"`
	BuildCache DiskKind  `json:"buildCache"`
	// TotalBytes and ReclaimableBytes are the sums of the four kinds.
	TotalBytes       uint64 `json:"totalBytes"`
	ReclaimableBytes uint64 `json:"reclaimableBytes"`
}

type DiskKind struct {
	// Count is how many there are, and Active how many are in use.
	Count  int `json:"count"`
	Active int `json:"active"`
	// SizeBytes is what they use, and ReclaimableBytes what removing the ones
	// that are not in use would free.
	SizeBytes        uint64 `json:"sizeBytes"`
	ReclaimableBytes uint64 `json:"reclaimableBytes"`
}

// DockerDiskUsage runs docker system df.
func DockerDiskUsage(ctx context.Context, docker Docker, now time.Time) (DiskUsage, error) {
	out, err := docker(ctx, "system", "df", "--format", "{{json .}}")
	if err != nil {
		return DiskUsage{}, err
	}
	usage, err := parseDiskUsage(out)
	usage.Time = now
	return usage, err
}

// dfLine is a line of docker system df's JSON. Docker writes counts and sizes
// as text, such as "12", "3.2GB" and "1.1GB (34%)".
type dfLine struct {
	Type        string `json:"Type"`
	TotalCount  string `json:"TotalCount"`
	Active      string `json:"Active"`
	Size        string `json:"Size"`
	Reclaimable string `json:"Reclaimable"`
}

func parseDiskUsage(out string) (DiskUsage, error) {
	var usage DiskUsage
	seen := 0
	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		if strings.TrimSpace(scanner.Text()) == "" {
			continue
		}
		var line dfLine
		if err := json.Unmarshal(scanner.Bytes(), &line); err != nil {
			return DiskUsage{}, fmt.Errorf("parse docker system df: %w", err)
		}
		var kind *DiskKind
		switch line.Type {
		case "Images":
			kind = &usage.Images
		case "Containers":
			kind = &usage.Containers
		case "Local Volumes":
			kind = &usage.Volumes
		case "Build Cache":
			kind = &usage.BuildCache
		default:
			continue
		}
		var err error
		if _, err = fmt.Sscan(line.TotalCount, &kind.Count); err != nil {
			return DiskUsage{}, fmt.Errorf("parse docker system df: count %q", line.TotalCount)
		}
		if _, err = fmt.Sscan(line.Active, &kind.Active); err != nil {
			return DiskUsage{}, fmt.Errorf("parse docker system df: active %q", line.Active)
		}
		if kind.SizeBytes, err = parseSize(line.Size); err != nil {
			return DiskUsage{}, fmt.Errorf("parse docker system df: %w", err)
		}
		// "1.1GB (34%)": the percentage is of the size.
		reclaim, _, _ := strings.Cut(line.Reclaimable, " ")
		if kind.ReclaimableBytes, err = parseSize(reclaim); err != nil {
			return DiskUsage{}, fmt.Errorf("parse docker system df: %w", err)
		}
		usage.TotalBytes += kind.SizeBytes
		usage.ReclaimableBytes += kind.ReclaimableBytes
		seen++
	}
	if err := scanner.Err(); err != nil {
		return DiskUsage{}, err
	}
	if seen == 0 {
		return DiskUsage{}, fmt.Errorf("parse docker system df: no usage listed")
	}
	return usage, nil
}

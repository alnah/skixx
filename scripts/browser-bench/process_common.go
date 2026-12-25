package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type processInfo struct {
	PID        int
	PPID       int
	RSSBytes   int64
	CPUSeconds float64
	PSSBytes   *int64
}

type processMetrics struct {
	PeakRSSBytes int64
	PeakPSSBytes *int64
	CPUSeconds   float64
	LastErr      error
}

type processTreeSample struct {
	RSSBytes int64
	PSSBytes int64
	HasPSS   bool
	CPUByPID map[int]float64
}

type processSampler struct {
	rootPID  int
	interval time.Duration
	stopCh   chan struct{}
	doneCh   chan struct{}
	metrics  processMetrics
}

func startProcessSampler(rootPID int, interval time.Duration) *processSampler {
	if interval <= 0 {
		interval = 50 * time.Millisecond
	}
	sampler := &processSampler{
		rootPID: rootPID, interval: interval,
		stopCh: make(chan struct{}), doneCh: make(chan struct{}),
	}
	go sampler.loop()
	return sampler
}

func (sampler *processSampler) Stop() processMetrics {
	close(sampler.stopCh)
	<-sampler.doneCh
	return sampler.metrics
}

func (sampler *processSampler) loop() {
	defer close(sampler.doneCh)
	ticker := time.NewTicker(sampler.interval)
	defer ticker.Stop()
	previousCPU := make(map[int]float64)
	sample := func() {
		tree, err := sampleProcessTree(context.Background(), sampler.rootPID)
		if err != nil {
			sampler.metrics.LastErr = err
			return
		}
		sampler.metrics.PeakRSSBytes = max(sampler.metrics.PeakRSSBytes, tree.RSSBytes)
		if tree.HasPSS {
			value := tree.PSSBytes
			if sampler.metrics.PeakPSSBytes == nil || value > *sampler.metrics.PeakPSSBytes {
				sampler.metrics.PeakPSSBytes = &value
			}
		}
		for pid, cpu := range tree.CPUByPID {
			last, seen := previousCPU[pid]
			delta := cpu - last
			if !seen || delta < 0 {
				delta = cpu
			}
			sampler.metrics.CPUSeconds += delta
			previousCPU[pid] = cpu
		}
		for pid := range previousCPU {
			if _, stillPresent := tree.CPUByPID[pid]; !stillPresent {
				delete(previousCPU, pid)
			}
		}
	}
	sample()
	for {
		select {
		case <-sampler.stopCh:
			sample()
			return
		case <-ticker.C:
			sample()
		}
	}
}

func sampleProcessTree(ctx context.Context, rootPID int) (processTreeSample, error) {
	table, err := readProcessTable(ctx)
	if err != nil {
		return processTreeSample{}, err
	}
	byPID := make(map[int]processInfo, len(table))
	children := make(map[int][]int, len(table))
	for _, info := range table {
		byPID[info.PID] = info
		children[info.PPID] = append(children[info.PPID], info.PID)
	}
	result := processTreeSample{CPUByPID: make(map[int]float64)}
	queue := []int{rootPID}
	visited := map[int]struct{}{}
	for len(queue) > 0 {
		pid := queue[0]
		queue = queue[1:]
		if _, seen := visited[pid]; seen {
			continue
		}
		visited[pid] = struct{}{}
		info, found := byPID[pid]
		if !found {
			continue
		}
		result.RSSBytes += info.RSSBytes
		result.CPUByPID[pid] = info.CPUSeconds
		if info.PSSBytes != nil {
			result.HasPSS = true
			result.PSSBytes += *info.PSSBytes
		}
		queue = append(queue, children[pid]...)
	}
	if len(result.CPUByPID) == 0 {
		return processTreeSample{}, fmt.Errorf("process %d not found", rootPID)
	}
	return result, nil
}

func parseCPUTime(raw string) (float64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, errors.New("empty CPU time")
	}
	days := 0
	if index := strings.IndexByte(raw, '-'); index >= 0 {
		parsedDays, err := strconv.Atoi(raw[:index])
		if err != nil {
			return 0, fmt.Errorf("parse CPU days %q: %w", raw, err)
		}
		days = parsedDays
		raw = raw[index+1:]
	}
	parts := strings.Split(raw, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, fmt.Errorf("parse CPU time %q: invalid format", raw)
	}
	var hours, minutes int
	var secondsPart string
	if len(parts) == 3 {
		parsedHours, err := strconv.Atoi(parts[0])
		if err != nil {
			return 0, fmt.Errorf("parse CPU hours %q: %w", raw, err)
		}
		hours = parsedHours
		parsedMinutes, err := strconv.Atoi(parts[1])
		if err != nil {
			return 0, fmt.Errorf("parse CPU minutes %q: %w", raw, err)
		}
		minutes = parsedMinutes
		secondsPart = parts[2]
	} else {
		parsedMinutes, err := strconv.Atoi(parts[0])
		if err != nil {
			return 0, fmt.Errorf("parse CPU minutes %q: %w", raw, err)
		}
		minutes = parsedMinutes
		secondsPart = parts[1]
	}
	seconds, err := strconv.ParseFloat(secondsPart, 64)
	if err != nil {
		return 0, fmt.Errorf("parse CPU seconds %q: %w", raw, err)
	}
	return float64(days*24*3600+hours*3600+minutes*60) + seconds, nil
}

func parsePSOutput(output string) []processInfo {
	var result []processInfo
	scanner := bufio.NewScanner(strings.NewReader(output))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 4 {
			continue
		}
		pid, pidErr := strconv.Atoi(fields[0])
		ppid, ppidErr := strconv.Atoi(fields[1])
		rssKiB, rssErr := strconv.ParseInt(fields[2], 10, 64)
		cpu, cpuErr := parseCPUTime(fields[3])
		if pidErr != nil || ppidErr != nil || rssErr != nil || cpuErr != nil {
			continue
		}
		result = append(result, processInfo{
			PID: pid, PPID: ppid, RSSBytes: rssKiB * 1024, CPUSeconds: cpu,
		})
	}
	return result
}

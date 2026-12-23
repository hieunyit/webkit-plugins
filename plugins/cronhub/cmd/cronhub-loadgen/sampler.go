package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// resourceSample is one `docker stats` reading of one container.
type resourceSample struct {
	At     time.Time
	Name   string
	CPU    float64 // percent of one core
	RSSMiB float64
	PIDs   int
}

type sampler struct {
	mu      sync.Mutex
	samples []resourceSample
}

func parseMiB(s string) float64 {
	s = strings.TrimSpace(strings.Split(s, "/")[0])
	mult := 1.0
	switch {
	case strings.HasSuffix(s, "GiB"):
		mult, s = 1024, strings.TrimSuffix(s, "GiB")
	case strings.HasSuffix(s, "MiB"):
		s = strings.TrimSuffix(s, "MiB")
	case strings.HasSuffix(s, "KiB"):
		mult, s = 1.0/1024, strings.TrimSuffix(s, "KiB")
	case strings.HasSuffix(s, "B"):
		mult, s = 1.0/(1024*1024), strings.TrimSuffix(s, "B")
	}
	v, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return v * mult
}

// run samples the containers of the Compose project every interval until ctx ends.
func (s *sampler) run(ctx context.Context, project string, interval time.Duration) {
	for ctx.Err() == nil {
		start := time.Now()
		ids, err := exec.CommandContext(ctx, "docker", "ps", "-q", "--filter", "label=com.docker.compose.project="+project).Output()
		if err == nil && len(bytes.TrimSpace(ids)) > 0 {
			args := append([]string{"stats", "--no-stream", "--format", "{{json .}}"}, strings.Fields(string(ids))...)
			out, e := exec.CommandContext(ctx, "docker", args...).Output()
			if e == nil {
				sc := bufio.NewScanner(bytes.NewReader(out))
				for sc.Scan() {
					var row struct {
						Name, CPUPerc, MemUsage, PIDs string
					}
					if json.Unmarshal(sc.Bytes(), &row) != nil {
						continue
					}
					cpu, _ := strconv.ParseFloat(strings.TrimSuffix(row.CPUPerc, "%"), 64)
					pids, _ := strconv.Atoi(row.PIDs)
					s.mu.Lock()
					s.samples = append(s.samples, resourceSample{At: start, Name: row.Name, CPU: cpu, RSSMiB: parseMiB(row.MemUsage), PIDs: pids})
					s.mu.Unlock()
				}
			}
		}
		if rest := interval - time.Since(start); rest > 0 {
			select {
			case <-ctx.Done():
			case <-time.After(rest):
			}
		}
	}
}

type resourceStat struct {
	Container string  `json:"container"`
	N         int     `json:"samples"`
	CPUMean   float64 `json:"cpu_mean_pct"`
	CPUP95    float64 `json:"cpu_p95_pct"`
	CPUMax    float64 `json:"cpu_max_pct"`
	RSSStart  float64 `json:"rss_start_mib"`
	RSSMax    float64 `json:"rss_max_mib"`
	RSSEnd    float64 `json:"rss_end_mib"`
	Growth    float64 `json:"rss_growth_pct"`
}

// stats aggregates the samples taken inside [from, to). Container names carry the compose service; `service` maps a
// container name to "webkit", "webkit2", "db", ... by suffix.
func (s *sampler) stats(from, to time.Time) []resourceStat {
	s.mu.Lock()
	defer s.mu.Unlock()
	by := map[string][]resourceSample{}
	for _, x := range s.samples {
		if x.At.Before(from) || !x.At.Before(to) {
			continue
		}
		by[x.Name] = append(by[x.Name], x)
	}
	var out []resourceStat
	for name, xs := range by {
		sort.Slice(xs, func(i, j int) bool { return xs[i].At.Before(xs[j].At) })
		cpus := make([]float64, len(xs))
		var sum float64
		st := resourceStat{Container: name, N: len(xs), RSSStart: xs[0].RSSMiB, RSSEnd: xs[len(xs)-1].RSSMiB}
		for i, x := range xs {
			cpus[i] = x.CPU
			sum += x.CPU
			if x.CPU > st.CPUMax {
				st.CPUMax = x.CPU
			}
			if x.RSSMiB > st.RSSMax {
				st.RSSMax = x.RSSMiB
			}
		}
		sort.Float64s(cpus)
		st.CPUMean, st.CPUP95 = sum/float64(len(xs)), quantile(cpus, .95)
		if st.RSSStart > 0 {
			st.Growth = (st.RSSEnd - st.RSSStart) / st.RSSStart * 100
		}
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Container < out[j].Container })
	return out
}

func (s *sampler) writeCSV(path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	_ = w.Write([]string{"time", "container", "cpu_pct", "rss_mib", "pids"})
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.samples {
		_ = w.Write([]string{x.At.UTC().Format(time.RFC3339), x.Name, fmt.Sprintf("%.1f", x.CPU), fmt.Sprintf("%.1f", x.RSSMiB), strconv.Itoa(x.PIDs)})
	}
	w.Flush()
	return w.Error()
}

// chaosEvent is one action on the stack and the instant it was issued.
type chaosEvent struct {
	At      time.Time `json:"at"`
	Offset  string    `json:"offset"`
	Action  string    `json:"action"`
	Service string    `json:"service"`
	Done    time.Time `json:"done"`
	Err     string    `json:"error,omitempty"`
}

type chaosStep struct {
	Offset  time.Duration
	Action  string
	Service string
}

// parseChaos reads "10m:restart:webkit,12m:kill:webkit2,13m:start:webkit2".
func parseChaos(spec string) ([]chaosStep, error) {
	var steps []chaosStep
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		f := strings.Split(part, ":")
		if len(f) != 3 {
			return nil, fmt.Errorf("chaos step %q: want offset:action:service", part)
		}
		d, err := time.ParseDuration(f[0])
		if err != nil {
			return nil, err
		}
		switch f[1] {
		case "restart", "kill", "start", "stop", "script", "pause", "resume":
		default:
			return nil, fmt.Errorf("chaos action %q is not one of restart, kill, start, stop, script, pause, resume", f[1])
		}
		steps = append(steps, chaosStep{d, f[1], f[2]})
	}
	sort.Slice(steps, func(i, j int) bool { return steps[i].Offset < steps[j].Offset })
	return steps, nil
}

// runChaos executes the steps relative to base. restart, stop, kill and start use the Compose command line given;
// script runs an executable (the rollback drill swaps images with it); pause and resume are done by the caller.
func runChaos(ctx context.Context, compose []string, base time.Time, steps []chaosStep, inProcess func(ctx context.Context, action string) error) []chaosEvent {
	var events []chaosEvent
	for _, st := range steps {
		select {
		case <-ctx.Done():
			return events
		case <-time.After(time.Until(base.Add(st.Offset))):
		}
		ev := chaosEvent{At: time.Now(), Offset: st.Offset.String(), Action: st.Action, Service: st.Service}
		var out []byte
		var err error
		switch st.Action {
		case "pause", "resume":
			err = inProcess(ctx, st.Action)
		case "script":
			out, err = exec.CommandContext(ctx, st.Service).CombinedOutput()
		default:
			args := append([]string{}, compose[1:]...)
			switch st.Action {
			case "restart":
				args = append(args, "restart", "-t", "10", st.Service)
			case "stop":
				args = append(args, "stop", "-t", "10", st.Service)
			case "kill":
				args = append(args, "kill", st.Service)
			case "start":
				args = append(args, "start", st.Service)
			}
			out, err = exec.CommandContext(ctx, compose[0], args...).CombinedOutput()
		}
		ev.Done = time.Now()
		if err != nil {
			ev.Err = strings.TrimSpace(string(out)) + " " + err.Error()
		}
		events = append(events, ev)
	}
	return events
}

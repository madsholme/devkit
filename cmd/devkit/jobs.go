package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	jobOutputLimit  = 1 << 20
	maxActiveJobs   = 8
	maxFinishedJobs = 32
)

type job struct {
	ID, Title string
	target    string
	mu        sync.Mutex
	output    []byte // ring indexed by absolute byte offset modulo jobOutputLimit
	total     int64
	finished  time.Time
	ok        bool
}

func (j *job) Write(p []byte) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.write(p)
	return len(p), nil
}

func (j *job) write(p []byte) {
	j.total += int64(len(p))
	if len(p) > jobOutputLimit {
		p = p[len(p)-jobOutputLimit:]
	}
	if need := min(j.total, jobOutputLimit); need > int64(len(j.output)) {
		b := make([]byte, min(jobOutputLimit, max(int(need), 2*len(j.output))))
		copy(b, j.output)
		j.output = b
	}
	at := (j.total - int64(len(p))) % jobOutputLimit
	n := copy(j.output[at:], p)
	copy(j.output, p[n:])
}

// since leaves an unfinished UTF-8 suffix for the next poll. When the ring
// wraps through a rune, skip its orphaned continuation bytes as part of the gap.
func (j *job) since(offset int64) (output string, next int64, done, ok, truncated bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	first := max(int64(0), j.total-jobOutputLimit)
	offset = max(0, min(offset, j.total))
	truncated = offset < first
	offset = max(offset, first)
	at := offset % jobOutputLimit
	n := j.total - offset
	beforeWrap := min(n, jobOutputLimit-at)
	output = string(j.output[at:at+beforeWrap]) + string(j.output[:n-beforeWrap])
	if truncated {
		for len(output) > 0 && !utf8.RuneStart(output[0]) {
			output = output[1:]
		}
	}
	next, done, ok = j.total, !j.finished.IsZero(), j.ok
	if !done {
		for i := len(output) - 1; i >= max(0, len(output)-utf8.UTFMax); i-- {
			if utf8.RuneStart(output[i]) {
				if !utf8.FullRuneInString(output[i:]) {
					next -= int64(len(output) - i)
					output = output[:i]
				}
				break
			}
		}
	}
	return
}

type jobs struct {
	after    func(plannedAction)
	mu       sync.Mutex
	list     map[string]*job
	finished []*job // in completion order
	next     int
}

func (s *jobs) trim(now time.Time) {
	for len(s.finished) > 0 {
		j := s.finished[0]
		if len(s.finished) <= maxFinishedJobs && now.Sub(j.finished) < time.Hour {
			break
		}
		delete(s.list, j.ID)
		s.finished[0] = nil
		s.finished = s.finished[1:]
	}
}

func (s *jobs) cleanup(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			s.mu.Lock()
			s.trim(now)
			s.mu.Unlock()
		}
	}
}

func (s *jobs) start(p plannedAction) (*job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range s.list {
		if j.finished.IsZero() && j.target == p.target {
			return nil, fail("%s is busy: %s is still running.", p.target, j.Title)
		}
	}
	if len(s.list)-len(s.finished) >= maxActiveJobs {
		return nil, fail("Too many dashboard jobs are running. Wait for one to finish.")
	}
	s.next++
	j := &job{ID: strconv.Itoa(s.next), Title: p.title, target: p.target}
	s.list[j.ID] = j
	fmt.Fprintf(j, "$ devkit %s\n", strings.Join(p.args, " "))
	run := runAction
	go func() {
		err := run(p, j)
		if s.after != nil {
			s.after(p)
		}
		s.finish(j, err)
	}()
	return j, nil
}

// Publish the final output and release the target only after the child has
// been reaped. Both locks protect finished, read from either poll or start.
func (s *jobs) finish(j *job, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j.mu.Lock()
	defer j.mu.Unlock()
	if err != nil {
		j.write([]byte("\n" + err.Error() + "\n"))
	}
	j.finished, j.ok = time.Now(), err == nil
	s.finished = append(s.finished, j)
	s.trim(j.finished)
}

func (s *jobs) get(id string) *job {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.list[id]
}

package main

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unsafe"
)

var (
	errCancelled = errors.New("controller requested cancellation")
	errTimedOut  = errors.New("local task timeout")
	errLease     = errors.New("execution authorization lost")
)

type outcome struct {
	status       string
	exitCode     *int
	log          string
	logTruncated bool
	// reason is the optional reason of a result or Local report (kill_switch, draining, launcher_unavailable).
	reason string
}

func execute(ctx context.Context, t task, credential *syscall.Credential, logLimit int, patterns []*regexp.Regexp) outcome {
	if ctx.Err() != nil {
		return canceledOutcome(ctx)
	}
	// Pdeathsig is tied to the OS thread that forked the child, not to the goroutine: if the Go runtime retired that
	// thread while the task runs, the kernel would send SIGKILL to a healthy task. The goroutine stays on its thread
	// from the fork until the task has ended (this function waits for it), so the thread cannot go away earlier. Runs
	// last for hours now, so a thread being parked and retired in that time is no longer a corner case.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	cmd := exec.Command(t.Executable, t.Args...)
	cmd.Dir = t.WorkingDir
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: credential, Setpgid: true, Pdeathsig: syscall.SIGKILL}
	cmd.WaitDelay = time.Second
	var logs *logCapture
	if t.CaptureOutput {
		logs = &logCapture{limit: logLimit, patterns: patterns}
		cmd.Stdout, cmd.Stderr = logs, logs
	}
	if err := orphans.start(cmd); err != nil {
		return outcome{status: "failed"}
	}
	defer orphans.release(cmd.Process.Pid)

	exited := make(chan error, 1)
	go func() { exited <- waitWithoutReaping(cmd.Process.Pid) }()
	var result outcome
	var waitErr error
	select {
	case waitErr = <-exited:
	case <-ctx.Done():
		result = canceledOutcome(ctx)
	}

	// Keep the process-group leader unreaped until group cleanup, so its
	// numeric PID cannot be recycled between observing exit and signaling.
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil && err != syscall.ESRCH {
		result.status = "unknown"
	}
	if err := cmd.Wait(); errors.Is(err, exec.ErrWaitDelay) || waitErr != nil {
		result.status = "unknown"
	}
	if result.status == "" {
		code := cmd.ProcessState.ExitCode()
		if code >= 0 {
			result.exitCode = &code
		}
		result.status = "failed"
		if cmd.ProcessState.Success() {
			result.status = "succeeded"
		}
	}
	if logs != nil {
		logs.flush()
		result.log = logs.output.String()
		result.logTruncated = logs.truncated
	}
	return result
}

func waitWithoutReaping(pid int) error {
	const waitPID = 1 // Linux P_PID for waitid(2).
	var info [16]uint64
	for {
		_, _, errno := syscall.Syscall6(syscall.SYS_WAITID, waitPID, uintptr(pid),
			uintptr(unsafe.Pointer(&info[0])), syscall.WEXITED|syscall.WNOWAIT, 0, 0)
		switch errno {
		case 0:
			return nil
		case syscall.EINTR:
			continue
		default:
			return errno
		}
	}
}

func canceledOutcome(ctx context.Context) outcome {
	switch context.Cause(ctx) {
	case errCancelled:
		return outcome{status: "cancelled"}
	case errTimedOut:
		return outcome{status: "timed_out"}
	case errKillSwitch:
		// Not cancelled: that means a controller cancel and is not a Local outcome (managed-scripts.md 4.5).
		return outcome{status: "failed", reason: reasonKillSwitch}
	default:
		return outcome{status: "unknown"}
	}
}

var defaultRedaction = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b(?:password|passwd|passphrase|secret|token|api[-_]?key|authorization)\b["']?\s*[:=].*`),
	regexp.MustCompile(`(?i)\b(?:bearer|basic)[ \t]+[A-Z0-9._~+/=-]+`),
	regexp.MustCompile(`\bwk(?:mt|en)_[A-Za-z0-9_-]+\b`),
}

func logPatterns(configured []string) ([]*regexp.Regexp, error) {
	patterns := append([]*regexp.Regexp(nil), defaultRedaction...)
	for _, pattern := range configured {
		if pattern == "" || len(pattern) > 1024 {
			return nil, errors.New("invalid log redaction pattern size")
		}
		expression, err := regexp.Compile(pattern)
		if err != nil {
			return nil, errors.New("invalid log redaction pattern")
		}
		patterns = append(patterns, expression)
	}
	return patterns, nil
}

type logCapture struct {
	limit     int
	patterns  []*regexp.Regexp
	line      []byte
	output    strings.Builder
	truncated bool
	// headTail keeps the first and the last half of the limit, with a marker between them, instead of only the first
	// part (managed-scripts.md 6.6): the end of a long run is where a failure is explained. Used for runs that may last
	// more than an hour.
	headTail bool
	tail     []string
	tailSize int
	skipLine bool
	headFull bool
	dropped  bool // head and tail: lines between them were dropped (the marker goes there)
}

// truncationMarker separates the head and the tail of a head+tail capture.
const truncationMarker = "[\u2026 truncated \u2026]\n"

func (l *logCapture) Write(data []byte) (int, error) {
	const maxLineBytes = 16 << 10
	size := len(data)
	for len(data) > 0 && (!l.truncated || l.headTail) {
		line, rest, complete := bytes.Cut(data, []byte{'\n'})
		if l.skipLine {
			// The rest of a line that was already cut (head and tail only).
			if !complete {
				break
			}
			l.skipLine, data = false, rest
			continue
		}
		if len(l.line)+len(line) > maxLineBytes {
			l.truncated = true
			if !l.headTail {
				l.line = nil
				break
			}
			// Head and tail: the over-long line is cut, and the capture goes on with the next line.
			l.line = append(l.line, line[:maxLineBytes-len(l.line)]...)
			l.flushLine(true)
			if !complete {
				l.skipLine = true
				break
			}
			data = rest
			continue
		}
		l.line = append(l.line, line...)
		if !complete {
			break
		}
		l.flushLine(true)
		data = rest
	}
	return size, nil
}

func (l *logCapture) flush() {
	if (!l.truncated || l.headTail) && len(l.line) != 0 && !l.skipLine {
		l.flushLine(false)
	}
	if l.headTail && (len(l.tail) > 0 || l.dropped) {
		if l.dropped {
			l.output.WriteString(truncationMarker)
		}
		for _, line := range l.tail {
			l.output.WriteString(line)
		}
		l.tail, l.tailSize = nil, 0
	}
}

func (l *logCapture) flushLine(newline bool) {
	line := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\t' || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, string(l.line))
	for _, pattern := range l.patterns {
		line = pattern.ReplaceAllString(line, "[REDACTED]")
	}
	if newline {
		line += "\n"
	}
	switch {
	case l.headTail:
		l.keepHeadTail(line)
	case l.output.Len()+len(line) > l.limit:
		l.truncated = true
	default:
		l.output.WriteString(line)
	}
	l.line = l.line[:0]
}

// keepHeadTail fills the head (half the limit), then keeps the latest lines in the tail. Nothing is dropped while the
// whole output fits the limit; once it does not, the marker takes its place between head and tail and the oldest tail
// lines go. A line that does not fit the tail room on its own is dropped.
func (l *logCapture) keepHeadTail(line string) {
	if !l.headFull && l.output.Len()+len(line) <= l.limit/2 {
		l.output.WriteString(line)
		return
	}
	l.headFull = true
	l.tail = append(l.tail, line)
	l.tailSize += len(line)
	for {
		room := l.limit - l.output.Len()
		if l.dropped {
			room -= len(truncationMarker)
		}
		if l.tailSize <= room {
			return
		}
		if !l.dropped {
			l.truncated, l.dropped = true, true
			continue
		}
		l.tailSize -= len(l.tail[0])
		l.tail = l.tail[1:]
	}
}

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
}

func (l *logCapture) Write(data []byte) (int, error) {
	const maxLineBytes = 16 << 10
	size := len(data)
	for len(data) > 0 && !l.truncated {
		line, rest, complete := bytes.Cut(data, []byte{'\n'})
		if len(l.line)+len(line) > maxLineBytes {
			l.truncated = true
			l.line = nil
			break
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
	if !l.truncated && len(l.line) != 0 {
		l.flushLine(false)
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
	if l.output.Len()+len(line) > l.limit {
		l.truncated = true
	} else {
		l.output.WriteString(line)
	}
	l.line = l.line[:0]
}

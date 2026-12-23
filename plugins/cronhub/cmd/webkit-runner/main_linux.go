package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := runCLI(ctx, os.Args[1:], os.Stdin); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if errors.Is(err, errReenrollRequired) {
			os.Exit(exitReenrollRequired)
		}
		os.Exit(1)
	}
}

func runCLI(ctx context.Context, args []string, input io.Reader) error {
	if len(args) == 0 || (args[0] != "run" && args[0] != "enroll") {
		return errors.New("usage: webkit-runner {run|enroll} --config PATH")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	path := flags.String("config", "/etc/webkit-runner/runner.json", "absolute path to local runner configuration")
	var token, tokenFile *string
	if args[0] == "enroll" {
		token = flags.String("token", "", "one-time enrollment token, or - to read standard input")
		tokenFile = flags.String("token-file", "", "protected file containing the one-time enrollment token")
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected additional runner arguments")
	}
	if os.Geteuid() != 0 {
		return errors.New("runner supervisor requires root to isolate task credentials")
	}
	cfg, err := loadConfig(*path)
	if err != nil {
		return err
	}
	state, err := openStateStore(cfg.StateDir)
	if err != nil {
		return err
	}
	defer state.lock.Close()

	if args[0] == "enroll" {
		value, err := readEnrollmentToken(*token, *tokenFile, input)
		if err != nil {
			return err
		}
		return enroll(ctx, cfg, state, value)
	}
	if err := requireNoNewPrivileges(); err != nil {
		return err
	}
	if err := becomeSubreaper(); err != nil {
		return fmt.Errorf("become child subreaper: %w", err)
	}
	go orphans.run(ctx)
	patterns, err := logPatterns(cfg.Redact)
	if err != nil {
		return err
	}
	creds, err := cfg.loadCredentials()
	if err != nil {
		return err
	}
	client, err := newAPIClient(cfg, creds)
	if err != nil {
		return err
	}
	service := runner{client: client, state: state, config: cfg, patterns: patterns, runTask: runAsTaskUser}
	defer func() { service.client.http.CloseIdleConnections() }()
	return service.run(ctx, creds)
}

func readEnrollmentToken(token, file string, input io.Reader) (string, error) {
	if (token == "") == (file == "") {
		return "", errors.New("specify exactly one of --token or --token-file")
	}
	if file == "" && token != "-" {
		return token, nil
	}
	var (
		data []byte
		err  error
	)
	if file != "" {
		data, err = readTrustedFile(file, 128, true)
	} else {
		data, err = readBounded(input, 128)
	}
	return strings.TrimSpace(string(data)), err
}

func requireNoNewPrivileges() error {
	const prGetNoNewPrivs = 39
	mode, _, errno := syscall.Syscall6(syscall.SYS_PRCTL, prGetNoNewPrivs, 0, 0, 0, 0, 0)
	if errno != 0 || mode != 1 {
		return errors.New("start the supervisor with Linux no_new_privs enabled")
	}
	return nil
}

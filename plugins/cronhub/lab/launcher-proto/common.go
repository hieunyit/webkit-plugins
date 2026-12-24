// LAB-ONLY PROTOTYPE. NOT PRODUCT CODE. See ../README.md.
//
// This file holds the wire types and fd-passing helpers shared by the launcher,
// the task-exec helper and the runner simulation.
package main

import (
	"fmt"
	"net"
	"os"
	"regexp"

	"golang.org/x/sys/unix"
)

var uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func isUUID(s string) bool { return uuidRe.MatchString(s) }

func logf(format string, a ...any) { fmt.Fprintf(os.Stderr, "lab: "+format+"\n", a...) }

// LauncherReq is the launcher/1 request. Unknown fields are refused.
type LauncherReq struct {
	V               int    `json:"v"`
	Op              string `json:"op"`
	AttemptID       string `json:"attempt_id,omitempty"`
	Kind            string `json:"kind,omitempty"`
	JobID           string `json:"job_id,omitempty"`
	Account         string `json:"account,omitempty"`
	DeadlineSeconds int    `json:"deadline_seconds,omitempty"`
}

type LauncherResp struct {
	OK             bool     `json:"ok"`
	Error          string   `json:"error,omitempty"`
	Unit           string   `json:"unit,omitempty"`
	Units          []string `json:"units,omitempty"`
	Active         string   `json:"active,omitempty"`
	Sub            string   `json:"sub,omitempty"`
	Result         string   `json:"result,omitempty"`
	ExecMainStatus int32    `json:"exec_main_status"`
	ExecMainCode   int32    `json:"exec_main_code"`
	Gone           bool     `json:"gone,omitempty"`
}

// ExecSpec is sent runner -> helper over the exec socket (with 2 fds). It carries no identity.
type ExecSpec struct {
	Interpreter string   `json:"interpreter"`
	Flags       []string `json:"flags"`
	Dir         string   `json:"dir"`
	Env         []string `json:"env"`
	Uid         *int     `json:"uid,omitempty"` // must be ignored by the helper (T-test: foreign uid)
}

type KillMsg struct {
	Kill bool `json:"kill"`
}

type FinalStatus struct {
	ExitCode int    `json:"exit_code"`
	Signal   string `json:"signal,omitempty"`
	Error    string `json:"error,omitempty"`
	UID      int    `json:"uid"`
}

func sendWithFds(c *net.UnixConn, payload []byte, fds []int) error {
	_, _, err := c.WriteMsgUnix(payload, unix.UnixRights(fds...), nil)
	return err
}

func recvWithFds(c *net.UnixConn, maxFds int) ([]byte, []int, error) {
	buf := make([]byte, 8192)
	oob := make([]byte, unix.CmsgSpace(4*maxFds))
	n, oobn, _, _, err := c.ReadMsgUnix(buf, oob)
	if err != nil {
		return nil, nil, err
	}
	msgs, err := unix.ParseSocketControlMessage(oob[:oobn])
	if err != nil {
		return nil, nil, err
	}
	var fds []int
	for i := range msgs {
		f, err := unix.ParseUnixRights(&msgs[i])
		if err != nil {
			return nil, nil, err
		}
		fds = append(fds, f...)
	}
	return buf[:n], fds, nil
}

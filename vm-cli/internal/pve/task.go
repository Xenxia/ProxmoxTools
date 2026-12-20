package pve

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// TaskStatus is the state of a worker task.
type TaskStatus struct {
	Status     string `json:"status"`     // "running" or "stopped"
	ExitStatus string `json:"exitstatus"` // "OK", "WARNINGS: n" or the error
}

// NodeOfUPID returns the node a task runs on: UPID:<node>:...
func NodeOfUPID(upid string) string {
	parts := strings.Split(upid, ":")
	if len(parts) < 2 {
		return ""
	}
	return parts[1]
}

// PollInterval is how often WaitTask checks a task.
var PollInterval = time.Second

// WaitTask blocks until the task stops. It returns nil when the task ended
// with OK or warnings, and an error carrying the end of the task log
// otherwise. A deadline on ctx bounds the wait.
func (c *Client) WaitTask(ctx context.Context, upid string) (warnings string, err error) {
	node := NodeOfUPID(upid)
	if node == "" {
		return "", fmt.Errorf("invalid task id %q", upid)
	}
	path := "/nodes/" + node + "/tasks/" + upid + "/status"
	for {
		var st TaskStatus
		if err := c.get(ctx, path, nil, &st); err != nil {
			return "", err
		}
		if st.Status == "stopped" {
			switch {
			case st.ExitStatus == "OK":
				return "", nil
			case strings.HasPrefix(st.ExitStatus, "WARNINGS"):
				return st.ExitStatus, nil
			default:
				return "", c.taskError(ctx, node, upid, st.ExitStatus)
			}
		}
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("task still running after the timeout (%s)", upid)
		case <-time.After(PollInterval):
		}
	}
}

// taskError builds an error from the exit status and the last log lines.
func (c *Client) taskError(ctx context.Context, node, upid, exit string) error {
	var lines []struct {
		T string `json:"t"`
	}
	_ = c.get(ctx, "/nodes/"+node+"/tasks/"+upid+"/log", url.Values{"limit": {"500"}}, &lines)
	var tail []string
	for i := len(lines) - 1; i >= 0 && len(tail) < 3; i-- {
		t := strings.TrimSpace(lines[i].T)
		if t == "" || t == exit || strings.HasPrefix(t, "TASK ERROR") {
			continue
		}
		tail = append([]string{t}, tail...)
	}
	if len(tail) == 0 {
		return fmt.Errorf("%s", exit)
	}
	return fmt.Errorf("%s (%s)", exit, strings.Join(tail, " | "))
}

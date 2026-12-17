// Package health decides whether a freshly started version works.
package health

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Checker waits for the node to become healthy. The fields are replaceable for
// tests; New fills in the real ones.
type Checker struct {
	Interval    time.Duration
	SystemState func(context.Context) string // as printed by systemctl is-system-running
	FailedUnits func(context.Context) string
	Kubelet     func(context.Context) error // nil error when healthy or not in use
}

// New returns a Checker for the running system.
func New() *Checker {
	return &Checker{
		Interval: 2 * time.Second,
		SystemState: func(ctx context.Context) string {
			return output(ctx, "systemctl", "is-system-running")
		},
		FailedUnits: func(ctx context.Context) string {
			var names []string
			for line := range strings.Lines(output(ctx, "systemctl", "list-units", "--failed", "--plain", "--no-legend")) {
				if f := strings.Fields(line); len(f) > 0 {
					names = append(names, f[0])
				}
			}
			return strings.Join(names, " ")
		},
		Kubelet: kubelet,
	}
}

// Wait returns nil once the node is healthy, or an error when a unit failed or
// ctx ends first.
func (c *Checker) Wait(ctx context.Context) error {
	last := errors.New("no check completed")
	for {
		switch state := c.SystemState(ctx); state {
		case "running":
			if last = c.Kubelet(ctx); last == nil {
				return nil
			}
		case "degraded":
			return fmt.Errorf("failed units: %s", c.FailedUnits(ctx))
		default:
			last = fmt.Errorf("system is %q", state)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("not healthy in time: %w", last)
		case <-time.After(c.Interval):
		}
	}
}

// kubelet checks the local health endpoint on nodes that have joined a cluster.
func kubelet(ctx context.Context) error {
	if _, err := os.Stat("/var/lib/kubelet/config.yaml"); err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:10248/healthz", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("kubelet: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("kubelet: healthz returned %s", resp.Status)
	}
	return nil
}

// output ignores the exit status: is-system-running uses it for the state.
func output(ctx context.Context, name string, args ...string) string {
	b, _ := exec.CommandContext(ctx, name, args...).Output()
	return strings.TrimSpace(string(b))
}

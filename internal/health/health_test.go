package health

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestWait(t *testing.T) {
	ok := func(context.Context) error { return nil }
	for name, tc := range map[string]struct {
		states  []string // the last one repeats
		kubelet func(context.Context) error
		want    string // empty for healthy
	}{
		"becomes healthy": {[]string{"starting", "running"}, ok, ""},
		"failed unit":     {[]string{"starting", "degraded"}, ok, "bad.service"},
		"never finishes":  {[]string{"starting"}, ok, `system is "starting"`},
		"kubelet down":    {[]string{"running"}, func(context.Context) error { return errors.New("kubelet: refused") }, "kubelet: refused"},
	} {
		t.Run(name, func(t *testing.T) {
			n := 0
			c := &Checker{
				Interval: time.Millisecond,
				SystemState: func(context.Context) string {
					s := tc.states[min(n, len(tc.states)-1)]
					n++
					return s
				},
				FailedUnits: func(context.Context) string { return "bad.service" },
				Kubelet:     tc.kubelet,
			}
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()
			err := c.Wait(ctx)
			if tc.want == "" && err != nil {
				t.Fatal(err)
			}
			if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("err = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

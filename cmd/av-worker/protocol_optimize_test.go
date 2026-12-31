package main

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/tileforge/octoconv-worker-av/internal/convert"
)

type testOptimizer struct {
	convert.OptimizeConverter
	run func(ctx context.Context) error
}

func (c testOptimizer) Convert(ctx context.Context, _, _ string, _ map[string]any) error {
	return c.run(ctx)
}

func TestOptimizeStopsWithoutUpload(t *testing.T) {
	for _, test := range []struct {
		name string
		stop bool
	}{
		{"cancel", true}, {"failed engine", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			terminal := make(chan string, 2)
			c := protocolTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch filepath.Base(r.URL.Path) {
				case "fail", "stopped":
					terminal <- filepath.Base(r.URL.Path)
				case "progress":
				case "mp4":
					if r.Method != http.MethodGet {
						t.Errorf("unexpected %s", r.Method)
					}
					_, _ = w.Write([]byte("source"))
					return
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
				}
				w.WriteHeader(http.StatusNoContent)
			}), nil)
			c.operation = convert.OperationOptimize
			c.engineLimit = time.Minute
			c.fileHTTP = c.coreHTTP
			a := renderAssignment(c, "mp4", "mp4", nil)
			a.CapabilityID = "octoconv.optimize.av"
			a.CapabilityVersion = 1
			c.lookupOp = func(op, from, to string) (convert.Converter, bool) {
				return testOptimizer{run: func(ctx context.Context) error {
					if test.stop {
						c.applyHeartbeat(controlJSON{CancelAttemptIDs: []string{a.AttemptID}})
						return ctx.Err()
					}
					return errors.New("media optimization failed")
				}}, true
			}
			if err := c.runAssignment(t.Context(), a, controlJSON{}); err != nil {
				t.Fatal(err)
			}
			if len(terminal) != 1 || (<-terminal == "stopped") != test.stop {
				t.Fatal("missing terminal report")
			}
		})
	}
}

//go:build integration

package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/tileforge/octoconv-worker-av/internal/convert"
)

func TestOptimizeUpload(t *testing.T) {
	file := filepath.Join(t.TempDir(), "source.mp4")
	cmd := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=128x128:r=12:d=1", "-f", "lavfi", "-i", "anullsrc=cl=mono:d=1", "-map", "0:v", "-map", "1:a", "-map", "1:a", "-metadata:s:a:0", "language=eng", "-metadata:s:a:1", "language=rus", "-c:v", "libx264", "-threads", "2", "-c:a", "aac", file)
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v %s", err, log)
	}
	src, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name  string
		input []byte
		limit int64
		pass  bool
	}{
		{"remux", src, 1 << 20, true}, {"invalid", []byte("invalid"), 1 << 20, false}, {"limit", src, 1, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			put := make(chan putBody, 1)
			terminal := make(chan string, 1)
			c := protocolTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method {
				case http.MethodGet:
					_, _ = w.Write(test.input)
					return
				case http.MethodPut:
					body, err := io.ReadAll(r.Body)
					if err != nil {
						t.Error(err)
					}
					put <- putBody{body: body, contentType: r.Header.Get("Content-Type")}
				default:
					switch filepath.Base(r.URL.Path) {
					case "complete":
						raw, _ := io.ReadAll(r.Body)
						select {
						case result := <-put:
							if err := acceptAVComplete(raw, map[string]putBody{"primary": result}); err != nil || len(result.body) > len(src) {
								t.Errorf("invalid uploaded primary: %v", err)
							}
						default:
							t.Error("missing upload")
						}
						terminal <- "complete"
					case "fail":
						var failure failJSON
						if err := json.NewDecoder(r.Body).Decode(&failure); err != nil {
							t.Error(err)
						}
						t.Logf("failure: %+v", failure)
						terminal <- "fail"
					}
				}
				w.WriteHeader(http.StatusNoContent)
			}), nil)
			c.fileHTTP = c.coreHTTP
			c.operation = "optimize"
			c.engineLimit = convert.DefaultEngineTimeout
			a := renderAssignment(c, "mp4", "mp4", nil)
			a.CapabilityID = "octoconv.optimize.av"
			a.CapabilityVersion = 1
			a.Limits.MaxOutputBytes = test.limit
			if err := c.runAssignment(t.Context(), a, controlJSON{}); err != nil {
				t.Fatal(err)
			}
			if len(terminal) != 1 || (<-terminal == "complete") != test.pass || len(put) != 0 {
				t.Fatal("unexpected terminal or upload")
			}
		})
	}
}

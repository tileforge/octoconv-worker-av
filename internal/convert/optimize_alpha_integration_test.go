//go:build integration

package convert

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/tileforge/octoconv-worker-av/internal/sandbox"
)

func TestOptimizeFFprobeAlphaFormats(t *testing.T) {
	raw, err := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-show_pixel_formats", "-show_entries", "pixel_format=name:pixel_format_flags=alpha", "-of", "json").Output()
	if err != nil {
		t.Fatal(err)
	}
	var formats struct {
		Pixels []struct {
			Name  string
			Flags struct{ Alpha int }
		} `json:"pixel_formats"`
	}
	if err := json.Unmarshal(raw, &formats); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, pixel := range formats.Pixels {
		if pixel.Flags.Alpha == 1 {
			count++
			if !(mediaStream{PixelFormat: pixel.Name}).mayHaveAlpha() {
				t.Errorf("unrecognized alpha format %s", pixel.Name)
			}
		}
	}
	if count == 0 {
		t.Fatal("ffprobe returned no alpha formats")
	}
	t.Logf("checked %d alpha pixel formats", count)
}

func TestOptimizeRealTransparency(t *testing.T) {
	optimizer := OptimizeConverter{}
	optimizer.threads = 2
	if helper := os.Getenv("AV_TEST_HELPER"); helper != "" {
		optimizer.AVConverter = optimizer.AVConverter.WithSandbox([]string{helper, sandbox.ExecMode})
	}
	for _, test := range []struct {
		name           string
		encode, decode []string
	}{
		{"mov", []string{"-c:v", "prores_ks", "-profile:v", "4", "-pix_fmt", "yuva444p10le"}, nil},
		{"webm", []string{"-c:v", "libvpx-vp9", "-pix_fmt", "yuva420p"}, []string{"-c:v", "libvpx-vp9"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			in, out := filepath.Join(dir, "in."+test.name), filepath.Join(dir, "out."+test.name)
			args := []string{"-f", "lavfi", "-i", "color=c=red@0.25:s=128x96:r=8:d=1,format=yuva420p", "-threads", "2"}
			args = append(args, test.encode...)
			fixtureCommand(t, dir, append(args, in)...)
			if err := optimizer.Convert(t.Context(), in, out, map[string]any{"mode": "lossy"}); !errors.Is(err, errVideoAlpha) {
				t.Fatalf("lossy: %v", err)
			}
			if _, err := os.Stat(out); !os.IsNotExist(err) {
				t.Fatal("unexpected lossy output")
			}
			if err := optimizer.Convert(t.Context(), in, out, nil); err != nil {
				t.Fatalf("lossless: %v", err)
			}
			alpha := func(path string) string {
				t.Helper()
				args := append([]string{"-v", "error"}, test.decode...)
				args = append(args, "-i", path, "-vf", "alphaextract", "-f", "hash", "-hash", "sha256", "pipe:1")
				data, err := exec.CommandContext(t.Context(), "ffmpeg", args...).CombinedOutput()
				if err != nil || len(data) == 0 {
					t.Fatalf("extract alpha: %v %s", err, data)
				}
				return string(data)
			}
			if alpha(in) != alpha(out) {
				t.Fatal("remux changed decoded transparency")
			}
		})
	}
}

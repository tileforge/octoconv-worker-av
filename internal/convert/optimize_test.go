package convert

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestOptimizeCandidate(t *testing.T) {
	for _, test := range []struct {
		name                string
		size                int
		change              func(string) string
		wantErr             error
		cancel, toolFailure bool
	}{
		{name: "smaller", size: 3},
		{name: "equal", size: 4},
		{name: "larger", size: 5},
		{name: "empty", size: 0, wantErr: errMediaRetention},
		{name: "oversize", size: 4, change: func(s string) string { return strings.Replace(s, `"duration":"2"`, `"duration":"14401"`, 1) }, wantErr: errMediaRetention},
		{name: "chapter lost", size: 5, change: func(s string) string { return strings.Replace(s, "section", "other", 1) }, wantErr: errMediaRetention},
		{name: "track changed", size: 5, change: func(s string) string { return strings.Replace(s, "aac", "opus", 1) }, wantErr: errMediaRetention},
		{name: "shorter", size: 5, change: func(s string) string { return strings.Replace(s, `"duration":"2"`, `"duration":"1"`, 1) }, wantErr: errMediaRetention},
		{name: "resized", size: 5, change: func(s string) string { return strings.Replace(s, "1920", "1280", 1) }, wantErr: errMediaRetention},
		{name: "language lost", size: 5, change: func(s string) string { return strings.Replace(s, "eng", "und", 1) }, wantErr: errMediaRetention},
		{name: "default changed", size: 5, change: func(s string) string { return strings.Replace(s, "default\":1", "default\":0", 1) }, wantErr: errMediaRetention},
		{name: "canceled after probe", size: 5, cancel: true, wantErr: context.Canceled},
		{name: "tool failure", size: 5, toolFailure: true, wantErr: errMediaEngine},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			dir := t.TempDir()
			src := filepath.Join(dir, "in.mp4")
			dst := filepath.Join(dir, "out.mp4")
			if err := os.WriteFile(src, []byte("orig"), 0600); err != nil {
				t.Fatal(err)
			}
			c := OptimizeConverter{}
			c.run = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				joined := " " + strings.Join(args, " ") + " "
				for _, want := range []string{" -protocol_whitelist file ", " -format_whitelist mov,mp4,m4a,3gp,3g2,mj2 ", " -enable_drefs 0 ", " -use_absolute_path 0 ", " -i file:"} {
					if !strings.Contains(joined, want) {
						t.Fatalf("%s missing %s: %s", name, want, joined)
					}
				}
				if name == "ffprobe" {
					if _, ok := ctx.Deadline(); !ok {
						t.Error("unbounded probe")
					}
					if !slices.Contains(args, "file:"+src) && test.change != nil {
						return []byte(test.change(optimizeMP4)), nil
					}
					return []byte(optimizeMP4), nil
				}
				if slices.Contains(args, "streamhash") {
					if !slices.Contains(args, "file:"+src) && test.cancel {
						cancel()
					}
					return []byte("0,v,SHA256=" + strings.Repeat("1", 64) + "\n1,a,SHA256=" + strings.Repeat("2", 64)), nil
				}
				if !strings.Contains(joined, " -map 0 -map_metadata 0 -map_chapters 0 -c copy ") || strings.Contains(joined, "libx264") {
					t.Fatalf("unexpected remux %s", joined)
				}
				if test.toolFailure {
					return nil, errors.New("private media data")
				}
				return nil, os.WriteFile(strings.TrimPrefix(args[len(args)-1], "file:"), []byte(strings.Repeat("x", test.size)), 0600)
			}
			err := c.Convert(ctx, src, dst, nil)
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("got %v, want %v", err, test.wantErr)
			}
			body, readErr := os.ReadFile(dst)
			if test.wantErr != nil {
				if !os.IsNotExist(readErr) {
					t.Fatal("failed conversion produced output")
				}
				return
			}
			want := "orig"
			if test.size < 4 {
				want = "xxx"
			}
			if readErr != nil || string(body) != want {
				t.Fatalf("got %q %v, want %q", body, readErr, want)
			}
		})
	}
}

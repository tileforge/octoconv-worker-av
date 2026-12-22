package convert

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestPosterCandidates(t *testing.T) {
	size := sampleWidth * sampleHeight
	sharp := make([]byte, size)
	blur := make([]byte, size)
	for i := range sharp {
		sharp[i] = byte(((i/8)%2)*180 + 35)
		blur[i] = byte(40 + i%sampleWidth)
	}
	if frameScore(sharp) < 0 || frameScore(blur) >= 0 || frameScore(make([]byte, size)) >= 0 || frameScore(bytes.Repeat([]byte{120}, size)) >= 0 || frameScore(sharp[1:]) >= 0 {
		t.Fatal("wrong sharpness or exposure decision")
	}
	var seeks []string
	c := AVConverter{run: func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if name != "ffmpeg" || !containsArg(args, "-map", "0:2") || args[len(args)-1] != "pipe:1" {
			t.Fatal(args)
		}
		for i, s := range args {
			if s == "-ss" {
				seeks = append(seeks, args[i+1])
				if args[i+1] == "15" {
					return sharp, nil
				}
				return blur, nil
			}
		}
		t.Fatal("missing seek")
		return nil, nil
	}}
	src := avSource{duration: 20 * time.Second, primary: avVideoStream{index: 2}}
	if at := c.posterTime(t.Context(), "in.mp4", src); at != 15 || !reflect.DeepEqual(seeks, []string{"10", "5", "15", "2", "18"}) {
		t.Fatal(at, seeks)
	}
}

func TestPosterSkipsBlackIntroAndRendersMotion(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "movie.mp4")
	out := filepath.Join(dir, "poster.png")
	clip := filepath.Join(dir, "clip.webp")
	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=black:s=320x180:r=10:d=2", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=10:d=2",
		"-filter_complex", "[0:v][1:v]concat=n=2:v=1:a=0[v]", "-map", "[v]", "-c:v", "mpeg4", input)
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(data))
	}
	c := AVRenderConverter{}.WithClip()
	if err := c.Convert(t.Context(), input, out, nil); err != nil {
		t.Fatal(err)
	}
	if c.clip.at < 2 || c.clip.at >= 4 {
		t.Fatalf("selected intro at %v", c.clip.at)
	}
	if err := c.RenderClip(t.Context(), input, clip, 320); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(clip)
	if err != nil || !bytes.Contains(raw, []byte("ANIM")) || bytes.Count(raw, []byte("ANMF")) < 2 {
		t.Fatal("missing animated WebP", err)
	}
}

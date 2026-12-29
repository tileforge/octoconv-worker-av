package convert

import (
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"golang.org/x/image/webp"
)

func TestStoryboardValidation(t *testing.T) {
	for _, opts := range []map[string]any{
		{"columns": 0}, {"rows": 7}, {"rows": 1.5}, {"width": math.NaN()}, {"width": 2561},
		{"timestamps": "true"}, {"selection": "random"}, {"timecode": 3}, {"layout": "tile"},
	} {
		if _, err := sheetSettings(opts); err == nil {
			t.Errorf("accepted %v", opts)
		}
	}
}

func TestSceneSelection(t *testing.T) {
	var samples []sceneSample
	for _, n := range []int{0, 0, 90, 90, 90, 90, 180, 90, 90, 40, 40} {
		f := sceneSample{score: 1}
		if n == 0 {
			f.score = -1
		}
		if n == 180 {
			f.score = 4
		}
		for j := range f.colour {
			f.colour[j] = byte(n)
		}
		if len(samples) > 0 {
			f.delta = distance(&f, &samples[len(samples)-1])
		}
		samples = append(samples, f)
	}
	if got := selectScenes(samples, 6); !slices.Equal(got, []int{3, 6, 9}) {
		t.Fatalf("intro, repeats or missing short scene: %v", got)
	}
	if got := selectScenes(samples, 1); !slices.Equal(got, []int{6}) {
		t.Fatalf("wrong automatic poster %v", got)
	}
	if got := selectScenes(samples[:2], 4); len(got) != 1 {
		t.Fatal("uniform clip must yield one frame")
	}
	if stamp(3723000, 4000000) != "01:02:03" || stamp(1234, 5200) != "00:01.234" {
		t.Fatal("timestamp format")
	}
}

func TestStoryboardFiles(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "input.mp4")
	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=black:s=320x180:r=8:d=1",
		"-f", "lavfi", "-i", "testsrc2=s=320x180:r=8:d=2",
		"-f", "lavfi", "-i", "smptebars=s=320x180:r=8:d=1",
		"-filter_complex", "[0:v][1:v][2:v]concat=n=3:v=1:a=0[v]", "-map", "[v]", "-c:v", "mpeg4", in)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	c, ok := Default.LookupOp(OperationStoryboard, "mp4", "webp")
	if !ok {
		t.Fatal("missing storyboard")
	}
	for _, mode := range []string{"interval", "scene", "auto"} {
		opts := map[string]any{"selection": mode, "columns": 2, "rows": 2, "width": 800}
		var sheet sheetLayout
		for _, fmt := range []string{"json", "png", "webp"} {
			out := filepath.Join(dir, mode+"."+fmt)
			if err := c.Convert(t.Context(), in, out, opts); err != nil {
				t.Fatal(mode, fmt, err)
			}
			f, err := os.Open(out)
			if err != nil {
				t.Fatal(err)
			}
			if fmt == "json" {
				err = json.NewDecoder(f).Decode(&sheet)
			} else {
				decode := png.Decode
				if fmt == "webp" {
					decode = webp.Decode
				}
				img, e := decode(f)
				if e != nil {
					t.Fatal(e)
				}
				if img.Bounds().Dx() != 800 || img.Bounds().Dy() != sheet.Height {
					t.Fatal(img.Bounds(), sheet)
				}
			}
			f.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
		if mode == "interval" && (len(sheet.Frames) != 4 || sheet.Frames[0].TimeMS != 500) {
			t.Fatal(sheet)
		}
		if mode == "scene" && (len(sheet.Frames) < 2 || sheet.Frames[0].TimeMS < 1000 || sheet.Frames[len(sheet.Frames)-1].TimeMS < 3000) {
			t.Fatal(sheet)
		}
		if mode == "auto" && (len(sheet.Frames) != 1 || sheet.Frames[0].TimeMS < 1000) {
			t.Fatal(sheet)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Nanosecond)
	cancel()
	if err := c.Convert(ctx, in, filepath.Join(dir, "cancel.webp"), nil); err == nil {
		t.Fatal("ignored cancellation")
	}
	if _, err := os.Stat(filepath.Join(dir, "cancel.webp")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected output after cancellation: %v", err)
	}
}

func TestBrightSlideWithDetails(t *testing.T) {
	slide := make([]byte, sampleWidth*sampleHeight)
	for i := range slide {
		slide[i] = 251
		if i%55 == 12 {
			slide[i] = 55
		}
	}
	if frameScore(slide) < 0 {
		t.Fatal("discarded high-contrast text on white")
	}
}

func TestSubtleSceneChangeOverLowFPSMotion(t *testing.T) {
	samples := make([]sceneSample, 12)
	for i := range samples {
		colour := byte(90)
		if i >= 6 {
			colour = 95
		}
		for j := range samples[i].colour {
			samples[i].colour[j] = colour
		}
		samples[i].score = 4
	}
	// Low frame rate motion produces jumps interleaved with holds.
	for i := 2; i < len(samples); i += 2 {
		samples[i].delta = 5
	}
	if got := selectScenes(samples, 4); len(got) != 1 {
		t.Fatalf("cadence mistaken for a scene cut: %v", got)
	}
	samples[6].delta = 8
	if got := selectScenes(samples, 4); len(got) != 2 {
		t.Fatalf("missed change over background motion: %v", got)
	}
	for i := range samples {
		samples[i].delta = 0
	}
	samples[6].delta = 5
	if got := selectScenes(samples, 4); len(got) != 2 {
		t.Fatalf("missed static slide change %v", got)
	}
}

func TestStoryboardShortPortrait(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "portrait.mp4")
	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=108x192:rate=24", "-frames:v", "1", "-c:v", "mpeg4", src)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	out := filepath.Join(dir, "single.png")
	if err := (StoryboardConverter{}).Convert(t.Context(), src, out, map[string]any{"width": 641, "timestamps": false}); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	if b.Dx() != 641 || b.Dy() != 360 {
		t.Fatal(b)
	}
	if img.At(0, 0) != img.At(640, 359) || img.At(0, 0) == img.At(320, 180) {
		t.Fatal("portrait padding or centre missing")
	}
}

func TestStoryboardTimeMap(t *testing.T) {
	opts, _ := sheetSettings(map[string]any{"columns": 6, "rows": 6, "width": 641})
	idx := []int{0, 3, 4, 5, 6, 7, 8}
	m := layout(opts, idx, 20*time.Second, 10)
	if m.Rows != 2 || m.Columns != 6 || m.Frames[6].TimeMS != 16000 || m.Frames[6].Y != m.TileHeight {
		t.Fatal(m)
	}
	for _, v := range m.Frames {
		if v.X < 0 || v.X+m.TileWidth > m.Width || v.Y < 0 || v.Y+m.TileHeight > m.Height {
			t.Fatal(v)
		}
	}
}

func TestStoryboardDisplayAspect(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "anamorphic.mp4")
	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=red:size=720x576:rate=1", "-vf", "setsar=16/15", "-t", "2", "-c:v", "png", src)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	out := filepath.Join(dir, "sheet.png")
	if err := (StoryboardConverter{}).Convert(t.Context(), src, out, map[string]any{"width": 800, "selection": "auto"}); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	// 720x576 at SAR 16:15 displays as 4:3. Fit a 600x450 image with 100px padding.
	red := 0
	for x := range img.Bounds().Dx() {
		r, g, _, _ := img.At(x, 225).RGBA()
		if r > 50000 && g < 5000 {
			red++
		}
	}
	if red != 600 {
		t.Fatalf("red width = %d, want 600", red)
	}
}

func TestStoryboardInterruptedWrite(t *testing.T) {
	out := filepath.Join(t.TempDir(), "partial.png")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := writeSheet(ctx, out, func(w io.Writer) error {
		if _, err := w.Write([]byte("partial")); err != nil {
			t.Fatal(err)
		}
		cancel()
		_, err := w.Write([]byte("more"))
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("write after cancellation: %v", err)
		}
		return err
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partial output remains: %v", err)
	}
}

func TestStoryboardBlankOpeningRectangle(t *testing.T) {
	in := make([]byte, sampleBytes*3)
	for i := 0; i < sampleWidth*sampleHeight; i++ {
		c := byte(128)
		if i/sampleWidth < 60 && i%sampleWidth < 110 {
			c = 246
		}
		for ch := range 3 {
			in[3*i+ch] = c
			if ch == 0 && c == 246 {
				in[3*i+ch] -= 5
			}
			in[sampleBytes+3*i+ch] = byte(i % 37 * 4)
			in[2*sampleBytes+3*i+ch] = in[sampleBytes+3*i+ch]
		}
	}
	dir := t.TempDir()
	stub := AVConverter{workDir: dir, run: func(_ context.Context, _ string, args ...string) ([]byte, error) {
		return nil, os.WriteFile(args[len(args)-1][len("file:"):], in, 0600)
	}}
	for _, mode := range []string{"scene", "auto", "interval"} {
		ids, err := stub.storyboardIndexes(t.Context(), "test.mp4", 0, "fps=8", 3, sheetOptions{selection: mode, columns: 3, rows: 1})
		if err != nil || len(ids) == 0 {
			t.Fatalf("frames %v: %v", ids, err)
		}
		if (mode == "interval") != (ids[0] == 0) {
			t.Fatalf("%s includes unexpected lead %v", mode, ids)
		}
	}
}

func TestStoryboardKeepOpeningBars(t *testing.T) {
	for _, contrast := range []byte{16, 100} {
		in := make([]byte, sampleBytes*2)
		for i := 0; i < sampleWidth*sampleHeight; i++ {
			for ch := range 3 {
				in[3*i+ch] = 80 + byte(i/8%2)*contrast
				in[sampleBytes+3*i+ch] = 160 + byte(i/8%2)*32
			}
		}
		dir := t.TempDir()
		stub := AVConverter{workDir: dir, run: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			return nil, os.WriteFile(args[len(args)-1][len("file:"):], in, 0600)
		}}
		ids, err := stub.storyboardIndexes(t.Context(), "test.mp4", 0, "fps=8", 2, sheetOptions{selection: "scene", columns: 2, rows: 1})
		if err != nil || !slices.Equal(ids, []int{0, 1}) {
			t.Fatalf("contrast %d, frames %v: %v", contrast, ids, err)
		}
	}
}

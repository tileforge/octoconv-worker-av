//go:build integration

package convert

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/tileforge/octoconv-worker-av/internal/sandbox"
)

func fixtureCommand(t *testing.T, directory string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "ffmpeg", append([]string{"-v", "error", "-nostdin", "-threads", "2"}, args...)...)
	cmd.Dir = directory
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %v %s", args, err, out)
	}
}

func TestOptimizeRealMedia(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"chapters.txt": ";FFMETADATA1\ntitle=Media test\n[CHAPTER]\nTIMEBASE=1/1000\nSTART=0\nEND=1000\ntitle=Глава 1\n[CHAPTER]\nTIMEBASE=1/1000\nSTART=1000\nEND=2000\ntitle=Part two\n",
		"s.srt":        "1\n00:00:00,200 --> 00:00:01,800\nHello\n",
		"info.txt":     "Exact attachment",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	fixtureCommand(t, dir, "-f", "lavfi", "-i", "testsrc2=s=64x64:d=1", "-frames:v", "1", "-threads", "1", "cover.jpg")
	audio := []string{"-f", "lavfi", "-i", "anoisesrc=duration=2:sample_rate=48000:seed=1"}
	video := append([]string{"-f", "lavfi", "-i", "testsrc2=s=240x144:r=20:d=2"}, audio...)
	fixtureCommand(t, dir, append(video, "-f", "lavfi", "-i", "anullsrc=r=48000:cl=mono:d=2", "-i", "chapters.txt", "-map", "0:v", "-map", "1:a", "-map", "2:a", "-map_chapters", "3", "-map_metadata", "3", "-metadata:s:a:0", "language=eng", "-metadata:s:a:1", "language=rus", "-c:v", "libx264", "-threads", "2", "-preset", "ultrafast", "-crf", "9", "-c:a", "aac", "fixture.mp4")...)
	fixtureCommand(t, dir, "-i", "fixture.mp4", "-map", "0:v", "-map", "0:a", "-map_chapters", "-1", "-c", "copy", "fixture.mov")
	fixtureCommand(t, dir, "-i", "fixture.mp4", "-i", "s.srt", "-map", "0:v", "-map", "0:a", "-map", "1:s", "-map_chapters", "0", "-metadata:s:s:0", "language=eng", "-disposition:s:0", "forced", "-c", "copy", "-attach", "info.txt", "-metadata:s:t:0", "mimetype=text/plain", "-attach", "cover.jpg", "-metadata:s:t:1", "mimetype=image/jpeg", "fixture.mkv")
	fixtureCommand(t, dir, append(video, "-c:v", "libvpx-vp9", "-threads", "2", "-cpu-used", "5", "-b:v", "0", "-crf", "8", "-c:a", "libopus", "fixture.webm")...)
	for name, codec := range map[string]string{"fixture.mp3": "libmp3lame", "fixture.m4a": "aac"} {
		fixtureCommand(t, dir, append(audio, "-i", "cover.jpg", "-map", "0:a", "-map", "1:v", "-c:v", "copy", "-disposition:v", "attached_pic", "-c:a", codec, "-b:a", "256k", "-metadata", "artist=OctoConv", name)...)
	}
	fixtureCommand(t, dir, append(audio, "-c:a", "libopus", "-b:a", "224k", "-metadata", "title=Audio", "fixture.ogg")...)
	fixtureCommand(t, dir, append(audio, "-c:a", "libvorbis", "-q:a", "9", "-metadata", "title=Vorbis", "vorbis.ogg")...)
	optimizer := OptimizeConverter{}
	optimizer.threads = 2
	if helper := os.Getenv("AV_TEST_HELPER"); helper != "" {
		optimizer.AVConverter = optimizer.AVConverter.WithSandbox([]string{helper, sandbox.ExecMode})
	}
	for _, name := range []string{"fixture.mp4", "fixture.mov", "fixture.mkv", "fixture.webm", "fixture.mp3", "fixture.m4a", "fixture.ogg", "vorbis.ogg"} {
		for _, mode := range []string{"lossless", "lossy"} {
			t.Run(name+"/"+mode, func(t *testing.T) {
				in := filepath.Join(dir, name)
				out := filepath.Join(dir, mode+name)
				var opts map[string]any
				if mode == "lossy" {
					opts = map[string]any{"mode": "lossy"}
				}
				if err := optimizer.Convert(t.Context(), in, out, opts); err != nil {
					t.Fatal(err)
				}
				src, err := os.ReadFile(in)
				if err != nil {
					t.Fatal(err)
				}
				dst, err := os.ReadFile(out)
				if err != nil {
					t.Fatal(err)
				}
				if len(dst) == 0 || len(dst) > len(src) || (len(dst) == len(src) && !bytes.Equal(dst, src)) {
					t.Fatalf("invalid size or changed original")
				}
				if mode == "lossy" && len(dst) == len(src) {
					t.Fatal("high bitrate fixture did not shrink")
				}
				probe := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-show_entries", "format=duration:stream=codec_name,channels,width,height:stream_tags=language,filename:stream_disposition=attached_pic,forced:chapter_tags=title", "-of", "csv", out)
				details, err := probe.CombinedOutput()
				if err != nil {
					t.Fatal(err)
				}
				t.Logf("%d -> %d bytes, identical=%v\n%s", len(src), len(dst), bytes.Equal(src, dst), details)
			})
		}
	}
}

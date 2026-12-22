package convert

import (
	"bytes"
	"context"
	"errors"
	"image"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"

	"github.com/HugoSmits86/nativewebp"
)

type clipSource struct {
	input        string
	at, duration float64
	index        int
}

// WithClip returns a per-job renderer. Never write selection state to the
// shared registry entry.
func (c AVRenderConverter) WithClip() AVRenderConverter {
	c.clip = &clipSource{}
	return c
}

// RenderClip reuses the successful poster's validated input, selected
// stream and timecode. Limit the clip to two seconds at six frames/s.
func (c AVRenderConverter) RenderClip(ctx context.Context, inPath, outPath string, edge int) error {
	p := c.clip
	if p == nil || p.input == "" || p.input != inPath || p.duration <= 0 || edge != 320 {
		return errors.New("av: missing clip source")
	}
	host := c.host()
	host.workDir = filepath.Dir(outPath)
	start := max(0.0, math.Min(p.at-1, p.duration-2))
	_, err := host.exec(ctx, "ffmpeg", "-y", "-nostdin", "-protocol_whitelist", "file,crypto",
		"-ss", strconv.FormatFloat(start, 'f', -1, 64), "-i", "file:"+inPath,
		"-map", "0:"+strconv.Itoa(p.index), "-an", "-t", "2", "-frames:v", "12", "-threads", "1",
		"-vf", "fps=6,"+avRenderFilter(edge), "-pix_fmt", "rgba", "-f", "rawvideo", "file:"+outPath)
	if err != nil {
		return err
	}
	return encodeClip(ctx, outPath, edge)
}

func encodeClip(ctx context.Context, path string, edge int) error {
	f, info, err := OpenJobFile(path)
	if err != nil {
		return err
	}
	defer f.Close()
	frameSize := int64(4 * edge * edge)
	if info.Size()%frameSize != 0 || info.Size() < 2*frameSize || info.Size() > 12*frameSize {
		return errors.New("av: incomplete clip")
	}
	animation := nativewebp.Animation{}
	for i := int64(0); i < info.Size()/frameSize; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		img := image.NewNRGBA(image.Rect(0, 0, edge, edge))
		if _, err := io.ReadFull(f, img.Pix); err != nil {
			return err
		}
		animation.Images = append(animation.Images, img)
		animation.Durations = append(animation.Durations, 167)
		animation.Disposals = append(animation.Disposals, 0)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var encoded bytes.Buffer
	if err := nativewebp.EncodeAll(&encoded, &animation, &nativewebp.Options{CompressionLevel: nativewebp.BestSpeed}); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if _, err := encoded.WriteTo(out); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

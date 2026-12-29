package convert

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/HugoSmits86/nativewebp"
)

const OperationStoryboard = "storyboard"

type StoryboardConverter struct{ AVRenderConverter }

func init() { Default.Register(StoryboardConverter{}) }

func (StoryboardConverter) Operation() string { return OperationStoryboard }

func (StoryboardConverter) Pairs() []Pair {
	var pairs []Pair
	for _, source := range avExtractSources {
		for _, target := range []string{"png", "webp", "json"} {
			pairs = append(pairs, Pair{From: source, To: target})
		}
	}
	return pairs
}

type sheetOptions struct {
	columns, rows, width int
	timestamps           bool
	selection            string
}

func sheetSettings(raw map[string]any) (sheetOptions, error) {
	opts := sheetOptions{columns: 4, rows: 4, width: 1600, timestamps: true, selection: "scene"}
	for k, v := range raw {
		switch k {
		case "columns", "rows", "width":
			n, ok := avNumber(v)
			low, high := 1.0, 6.0
			if k == "width" {
				low, high = 640, 2560
			}
			if !ok || n != math.Trunc(n) || n < low || n > high {
				return opts, fmt.Errorf("invalid storyboard %s", k)
			}
			switch k {
			case "columns":
				opts.columns = int(n)
			case "rows":
				opts.rows = int(n)
			case "width":
				opts.width = int(n)
			}
		case "timestamps":
			b, ok := v.(bool)
			if !ok {
				return opts, errors.New("invalid timestamps")
			}
			opts.timestamps = b
		case "selection":
			s, ok := v.(string)
			if !ok || (s != "scene" && s != "interval" && s != "auto") {
				return opts, errors.New("invalid selection")
			}
			opts.selection = s
		default:
			return opts, errors.New("unknown storyboard option")
		}
	}
	if opts.selection == "auto" {
		opts.columns = 1
		opts.rows = 1
		opts.timestamps = false
	}
	return opts, nil
}

type sheetTile struct {
	TimeMS int64 `json:"time_ms"`
	X      int   `json:"x"`
	Y      int   `json:"y"`
}
type sheetLayout struct {
	DurationMS int64       `json:"duration_ms"`
	Selection  string      `json:"selection"`
	Width      int         `json:"width"`
	Height     int         `json:"height"`
	TileWidth  int         `json:"tile_width"`
	TileHeight int         `json:"tile_height"`
	Columns    int         `json:"columns"`
	Rows       int         `json:"rows"`
	Frames     []sheetTile `json:"frames"`
}

func layout(o sheetOptions, indexes []int, d time.Duration, count int) sheetLayout {
	cols := min(o.columns, len(indexes))
	rows := (len(indexes) + cols - 1) / cols
	w := o.width / cols
	h := min(w*9/16, 4096/rows)
	sheet := sheetLayout{
		Selection: o.selection, DurationMS: d.Milliseconds(), Width: o.width, Height: rows * h,
		Columns: cols, Rows: rows, TileWidth: w, TileHeight: h,
	}
	for i, f := range indexes {
		sheet.Frames = append(sheet.Frames, sheetTile{
			TimeMS: (int64(f) * d.Milliseconds()) / int64(count),
			X:      (i%cols)*w + (o.width-cols*w)/2, Y: (i / cols) * h,
		})
	}
	return sheet
}

func (c StoryboardConverter) Convert(ctx context.Context, input, out string, raw map[string]any) error {
	o, err := sheetSettings(raw)
	if err != nil {
		return err
	}
	target := NormalizeFormat(filepath.Ext(out))
	if !avRenderPair(NormalizeFormat(filepath.Ext(input)), "png") || (target != "png" && target != "webp" && target != "json") {
		return errors.New("unsupported storyboard pair")
	}
	host := c.host()
	host.workDir = filepath.Dir(out)
	probeCtx, cancel := context.WithTimeout(ctx, avProbeTimeout)
	defer cancel()
	src, err := host.probe(probeCtx, input)
	if err != nil {
		return fmt.Errorf("probe storyboard: %w", err)
	}
	if src.duration <= 0 {
		return errors.New("missing video duration")
	}
	if err = enforceMaxDuration(src.duration); err != nil {
		return err
	}
	if err = enforceMaxHeight(src.streams); err != nil {
		return err
	}
	// Never materialize more than 1440 analysis frames, even for a four-hour input.
	count := min(1440, max(1, int(math.Ceil(src.duration.Seconds()*8))))
	sample := fmt.Sprintf("fps=fps=%.10f:start_time=0:round=up:eof_action=pass", float64(count)/src.duration.Seconds())
	indexes, err := host.storyboardIndexes(ctx, input, src.primary.index, sample, count, o)
	if err != nil {
		return err
	}
	sheet := layout(o, indexes, src.duration, count)
	var canvas *image.RGBA
	if target != "json" {
		canvas, err = host.drawSheet(ctx, input, src.primary.index, sample, indexes, sheet, o.timestamps)
		if err != nil {
			return err
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return writeSheet(ctx, out, func(dst io.Writer) error {
		switch target {
		case "json":
			return json.NewEncoder(dst).Encode(sheet)
		case "png":
			return png.Encode(dst, canvas)
		default:
			return nativewebp.Encode(dst, canvas, &nativewebp.Options{CompressionLevel: nativewebp.BestSpeed})
		}
	})
}

type sheetWriter struct {
	ctx  context.Context
	file *os.File
}

func (w sheetWriter) Write(b []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.file.Write(b)
}

func writeSheet(ctx context.Context, out string, encode func(io.Writer) error) error {
	file, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	err = encode(sheetWriter{ctx: ctx, file: file})
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		_ = os.Remove(out)
	}
	return err
}

// Capture fixed-size RGB frames in the per-job directory. Both passes use the
// same sample clock and stream, so no untrusted timestamps enter a filter.
func (host AVConverter) capture(ctx context.Context, input string, stream int, filter string, frames, size int) ([]byte, error) {
	f, err := os.CreateTemp(host.workDir, "sheet-*.rgb")
	if err != nil {
		return nil, err
	}
	path := f.Name()
	defer os.Remove(path)
	if err = f.Close(); err != nil {
		return nil, err
	}
	_, err = host.exec(ctx, "ffmpeg", "-y", "-v", "error", "-nostdin", "-protocol_whitelist", "file,crypto",
		"-threads", strconv.Itoa(host.threadCount()), "-i", "file:"+input, "-map", "0:"+strconv.Itoa(stream),
		"-an", "-sn", "-dn", "-filter_threads", "1", "-vf", filter, "-frames:v", strconv.Itoa(frames),
		"-fps_mode", "passthrough", "-pix_fmt", "rgb24", "-threads", "1", "-f", "rawvideo", "file:"+path)
	if err != nil {
		return nil, fmt.Errorf("storyboard frames: %w", err)
	}
	in, info, err := OpenJobFile(path)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	if info.Size() <= 0 || info.Size() > int64(frames*size) || info.Size()%int64(size) != 0 {
		return nil, errors.New("incomplete storyboard samples")
	}
	b := make([]byte, info.Size())
	_, err = io.ReadFull(in, b)
	return b, err
}

func (host AVConverter) drawSheet(ctx context.Context, input string, stream int, sample string, indexes []int, s sheetLayout, labels bool) (*image.RGBA, error) {
	terms := make([]string, len(indexes))
	for i, f := range indexes {
		terms[i] = "eq(n," + strconv.Itoa(f) + ")"
	}
	w, h := s.TileWidth, s.TileHeight
	// Raw RGB cannot carry a sample aspect ratio. Fit the display aspect
	// into the tile and produce square pixels before padding.
	filter := fmt.Sprintf(
		"%s,select='%s',scale=w='max(1,min(%d,round(%d*dar)))':"+
			"h='max(1,min(%d,round(%d/dar)))':flags=lanczos,setsar=1,"+
			"format=rgb24,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:color=0x151d26",
		sample,
		strings.Join(terms, "+"),
		w, h, h, w, w, h,
	)
	stride := w * h * 3
	data, err := host.capture(ctx, input, stream, filter, len(indexes), stride)
	if err != nil {
		return nil, err
	}
	if len(data) != len(indexes)*stride {
		return nil, errors.New("missing storyboard frame")
	}
	img := image.NewRGBA(image.Rect(0, 0, s.Width, s.Height))
	for y := 0; y < s.Height; y++ {
		for x := 0; x < s.Width; x++ {
			img.SetRGBA(x, y, color.RGBA{21, 29, 38, 255})
		}
	}
	for i, tile := range s.Frames {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		for y := range h {
			src := data[i*stride+y*w*3:]
			for x := range w {
				j := x * 3
				img.SetRGBA(tile.X+x, tile.Y+y, color.RGBA{src[j], src[j+1], src[j+2], 255})
			}
		}
		if labels {
			if err := labelTime(img, tile, w, h, s.DurationMS); err != nil {
				return nil, err
			}
		}
	}
	return img, nil
}

package convert

import (
	"context"
	"errors"
	"os"
	"path/filepath"
)

const OperationOptimize = "optimize"

var (
	errMediaRetention = errors.New("cannot preserve media tracks, chapters or cover art")
	errMediaOptions   = errors.New("invalid media optimization options")
	errMediaEngine    = errors.New("media optimization failed")
)

// OptimizeConverter uses the live AV worker's engine and sandbox for every pass.
type OptimizeConverter struct{ AVConverter }

func init() { Default.Register(OptimizeConverter{}) }

func (OptimizeConverter) Operation() string { return OperationOptimize }

func (OptimizeConverter) Pairs() []Pair {
	return []Pair{{"mp4", "mp4"}, {"mov", "mov"}, {"mkv", "mkv"}, {"webm", "webm"}, {"mp3", "mp3"}, {"m4a", "m4a"}, {"ogg", "ogg"}}
}

func (c OptimizeConverter) Convert(ctx context.Context, in, out string, opts map[string]any) error {
	format := NormalizeFormat(filepath.Ext(in))
	if err := ValidateOptimize(format, NormalizeFormat(filepath.Ext(out)), opts); err != nil {
		return err
	}
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		return errMediaEngine
	}
	host := c.AVConverter
	host.workDir = filepath.Dir(out)
	lossy := opts["mode"] == "lossy"
	source, err := host.inspectMedia(ctx, in, format, lossy)
	if err != nil {
		return err
	}

	// Never expose an unverified candidate as the primary artifact.
	tmp, err := os.MkdirTemp(host.workDir, "candidate-")
	if err != nil {
		return errMediaEngine
	}
	defer os.RemoveAll(tmp)
	candidate := filepath.Join(tmp, "out."+format)
	level, _ := opts["level"].(string)
	args, err := host.optimizeArgs(ctx, source, in, candidate, format, lossy, level)
	if err != nil {
		return err
	}
	if err := host.mediaCommand(ctx, args); err != nil {
		return err
	}
	result, err := host.inspectMedia(ctx, candidate, format, lossy)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || errors.Is(err, errMediaEngine) {
			return err
		}
		return errMediaRetention
	}
	if !source.retained(result, format, lossy) {
		return errMediaRetention
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// The source and candidate live in the same private job directory.
	// Linking the original avoids copying up to 2 GiB on a tie.
	if result.size >= source.size {
		err = os.Link(in, out)
	} else {
		err = os.Rename(candidate, out)
	}
	if err != nil {
		return errMediaEngine
	}
	return ctx.Err()
}

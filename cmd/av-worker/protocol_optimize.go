package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/tileforge/octoconv-worker-av/internal/convert"
)

// Stream large originals and optimized files through the private job
// directory so a 2 GiB input does not require several GiB of Go heap.
func (c *protocolClient) runOptimize(parent, attempt context.Context, flag *stopFlag, a assignmentJSON, opts map[string]any) error {
	fail := func(err error) error {
		if done, stopErr := c.alreadyStopped(parent, flag); done {
			return stopErr
		}
		if errors.Is(err, errOriginRejected) {
			return errOriginRejected
		}
		return c.fail(parent, a, avEngineCode(err), safeMessage(err))
	}
	in, out := a.Inputs[0], a.Outputs[0]
	dir, err := os.MkdirTemp("", "octoconv-av-")
	if err != nil {
		return fail(errors.New("media workspace unavailable"))
	}
	defer os.RemoveAll(dir)
	src, dst := filepath.Join(dir, "in."+in.Format), filepath.Join(dir, "out."+out.Format)
	if err := c.downloadMedia(attempt, in.Href, src); err != nil {
		return fail(err)
	}
	if stopped, err := c.reportProgress(parent, attempt, flag, a, 0); stopped || err != nil {
		return err
	}

	lookup := c.lookupOp
	if lookup == nil {
		lookup = convert.Default.LookupOp
	}
	conv, ok := lookup(c.operation, in.Format, out.Format)
	if !ok {
		return fail(errors.New("unsupported media format"))
	}
	bounded, cancel := context.WithTimeout(attempt, c.engineLimit)
	err = conv.Convert(bounded, src, dst, opts)
	if bounded.Err() != nil {
		err = bounded.Err()
	}
	cancel()
	if err != nil {
		return fail(err)
	}

	f, info, err := convert.OpenJobFile(dst)
	if err != nil {
		return fail(errors.New("media output missing"))
	}
	defer f.Close()
	if info.Size() <= 0 || info.Size() > maxProtocolFileBytes || (a.Limits.MaxOutputBytes > 0 && info.Size() > a.Limits.MaxOutputBytes) {
		return fail(errOutputTooLarge)
	}
	if done, err := c.alreadyStopped(parent, flag); done {
		return err
	}
	if stopped, err := c.reportProgress(parent, attempt, flag, a, 99); stopped || err != nil {
		return err
	}
	flag.mu.Lock()
	lease := flag.previewLease
	flag.mu.Unlock()
	if !time.Now().Before(lease) {
		return c.lostLease(parent, flag, a)
	}
	artifact, err := c.uploadMedia(attempt, out, f, info.Size())
	if err != nil {
		return fail(err)
	}
	if done, err := c.alreadyStopped(parent, flag); done {
		return err
	}
	return c.complete(parent, flag, a, []artifactJSON{artifact}, nil)
}

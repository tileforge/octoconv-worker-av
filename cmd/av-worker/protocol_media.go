package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"

	"github.com/tileforge/octoconv-worker-av/internal/convert"
)

func (c *protocolClient) downloadMedia(ctx context.Context, href, path string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, href, nil)
	if err != nil {
		return errOriginRejected
	}
	resp, err := c.fileHTTP.Do(req)
	if err != nil {
		return scrubURL(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || resp.ContentLength > maxProtocolFileBytes {
		return errors.New("media download failed")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("media workspace unavailable")
	}
	n, err := io.Copy(f, io.LimitReader(resp.Body, maxProtocolFileBytes+1))
	closeErr := f.Close()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil || closeErr != nil || n <= 0 || n > maxProtocolFileBytes {
		return errors.New("media download failed")
	}
	return nil
}

func (c *protocolClient) uploadMedia(ctx context.Context, out fileLinkJSON, f *os.File, size int64) (artifactJSON, error) {
	artifact := artifactJSON{Role: "primary", Ordinal: out.Ordinal, Format: out.Format, ContentType: convert.MIMEType(out.Format), ByteSize: size}
	// Compute the receipt before PUT. A server can respond before its
	// transport finishes reading the request body.
	sum := sha256.New()
	for offset := int64(0); offset < size; {
		if err := ctx.Err(); err != nil {
			return artifact, err
		}
		chunk := min(size-offset, 8<<20)
		n, err := io.Copy(sum, io.NewSectionReader(f, offset, chunk))
		if err != nil || n != chunk {
			return artifact, errors.New("media output unreadable")
		}
		offset += n
	}
	artifact.SHA256 = hex.EncodeToString(sum.Sum(nil))
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, out.Href, io.NewSectionReader(f, 0, size))
	if err != nil {
		return artifact, errOriginRejected
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", artifact.ContentType)
	resp, err := c.fileHTTP.Do(req)
	if err != nil {
		return artifact, scrubURL(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return artifact, errors.New("media upload failed")
	}
	return artifact, ctx.Err()
}

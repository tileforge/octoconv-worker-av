package convert

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

var errMediaInput = errors.New("invalid or unsupported media file")

const mediaEntries = "format=format_name,duration:format_tags:stream=index,codec_type,codec_name,codec_tag_string,pix_fmt,width,height,sample_aspect_ratio,channels,channel_layout,sample_rate,start_time,duration,nb_read_packets,extradata_hash:stream_tags:stream_disposition:stream_side_data=rotation:chapter=start_time,end_time:chapter_tags"

func (c AVConverter) inspectMedia(ctx context.Context, path, format string, lossy bool) (mediaFile, error) {
	var m mediaFile
	if err := ctx.Err(); err != nil {
		return m, err
	}
	info, err := statOutput(path)
	if err != nil || info.Size() <= 0 || info.Size() > MaxFileBytes {
		return m, errMediaInput
	}
	m.size = info.Size()
	probeCtx, cancel := context.WithTimeout(ctx, avProbeTimeout)
	defer cancel()
	args := append([]string{"-of", "json", "-count_packets", "-show_data_hash", "sha256", "-show_entries", mediaEntries}, mediaInput(path, format)...)
	raw, err := c.exec(probeCtx, "ffprobe", args...)
	if probeCtx.Err() != nil {
		return m, probeCtx.Err()
	}
	if err != nil || len(raw) >= 1<<20 || json.Unmarshal(raw, &m) != nil || !m.matchesContainer(path, format) {
		return m, errMediaInput
	}
	if err := m.validate(format, lossy); err != nil {
		return m, err
	}

	// Hash packet payloads without decoding. A stream count alone cannot
	// distinguish two same-language tracks or detect an altered cover.
	// FFmpeg 9 defaults to a different streamhash header and columns.
	args = append(c.mediaFFmpeg(path, format), "-map", "0", "-c", "copy",
		"-f", "streamhash", "-format_version", "1", "-hash", "sha256", "pipe:1")
	raw, err = c.exec(ctx, "ffmpeg", args...)
	if ctx.Err() != nil {
		return m, ctx.Err()
	}
	if err != nil {
		return m, errMediaEngine
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != len(m.Streams) {
		return m, errMediaRetention
	}
	for i, line := range lines {
		prefix := strconv.Itoa(i) + "," + m.Streams[i].Kind[:1] + ",SHA256="
		if m.Streams[i].Kind == "attachment" {
			prefix = strconv.Itoa(i) + ",t,SHA256="
		}
		digest, ok := strings.CutPrefix(line, prefix)
		if _, err := hex.DecodeString(digest); !ok || len(digest) != 64 || err != nil {
			return m, errMediaRetention
		}
		m.Streams[i].digest = digest
	}
	return m, nil
}

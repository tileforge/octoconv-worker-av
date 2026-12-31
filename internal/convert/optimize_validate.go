package convert

import (
	"errors"
	"strconv"
)

var errVideoAlpha = errors.New("cannot preserve video transparency in lossy mode")

func (m mediaFile) validate(format string, lossy bool) error {
	duration, err := parseProbedDuration(m.Format.Duration)
	if err != nil || duration <= 0 {
		return errMediaInput
	}
	if err := enforceMaxDuration(duration); err != nil {
		return err
	}
	video, audio := 0, 0
	for i, s := range m.Streams {
		if s.Index != i || len(s.Disposition) == 0 || (s.Codec == "" && s.Kind != "attachment") {
			return errMediaRetention
		}
		if s.Duration != "" {
			d, err := parseProbedDuration(s.Duration)
			if err != nil || d > avMaxSourceDuration {
				return errMediaRetention
			}
		}
		packets, _ := strconv.ParseInt(s.Packets, 10, 64)
		switch s.Kind {
		case "video":
			if s.Height <= 0 || s.Width <= 0 || s.Height > avMaxSourceResolutionHeight || packets <= 0 {
				return errMediaRetention
			}
			if s.cover() {
				if packets != 1 || format == "ogg" {
					return errMediaRetention
				}
				continue
			}
			video++
			if lossy {
				if s.mayHaveAlpha() {
					return errVideoAlpha
				}
				if err := enforceReencodeBound(s.Width, s.Height); err != nil {
					return err
				}
			}
		case "audio":
			if packets <= 0 || s.Channels <= 0 || s.SampleRate == "" {
				return errMediaRetention
			}
			if format == "ogg" && s.Codec != "opus" && s.Codec != "vorbis" {
				return errMediaRetention
			}
			audio++
		case "subtitle":
			if packets <= 0 || audioFormat(format) {
				return errMediaRetention
			}
		case "attachment":
			if format != "mkv" || s.Extra == "" {
				return errMediaRetention
			}
		case "data":
			if (format != "mov" && format != "mp4" && format != "m4a") || len(m.Chapters) == 0 || s.Codec != "bin_data" || s.Tag != "text" {
				return errMediaRetention
			}
		default:
			return errMediaRetention
		}
	}
	if audioFormat(format) {
		if audio == 0 || video != 0 {
			return errMediaRetention
		}
	} else if video != 1 {
		return errMediaRetention
	}
	return nil
}

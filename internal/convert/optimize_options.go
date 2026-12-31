package convert

import "strconv"

// ValidateOptimize checks the assignment before downloading any media.
func ValidateOptimize(from, to string, opts map[string]any) error {
	if from != to || mediaDemuxer(from) == "" {
		return errMediaOptions
	}
	for k, v := range opts {
		switch k {
		case "mode":
			if v != "lossless" && v != "lossy" {
				return errMediaOptions
			}
		case "level":
			if opts["mode"] != "lossy" || (v != "light" && v != "balanced" && v != "strong") {
				return errMediaOptions
			}
		default:
			return errMediaOptions
		}
	}
	return nil
}

func (s mediaStream) encode(format string) bool {
	if audioFormat(format) {
		return s.Kind == "audio"
	}
	return s.Kind == "video" && !s.cover()
}

func (s mediaStream) encoderArgs(format, level string, threads int) []string {
	pick := func(light, balanced, strong string) string {
		switch level {
		case "light":
			return light
		case "strong":
			return strong
		default:
			return balanced
		}
	}
	id := ":" + strconv.Itoa(s.Index)
	args := []string{"-threads" + id, strconv.Itoa(threads), "-c" + id}
	if s.Kind == "video" {
		if format == "webm" {
			return append(args, "libvpx-vp9", "-b"+id, "0", "-crf"+id, pick("24", "32", "40"), "-cpu-used"+id, "4", "-fps_mode"+id, "passthrough")
		}
		return append(args, "libx264", "-preset"+id, "veryfast", "-crf"+id, pick("20", "25", "30"), "-fps_mode"+id, "passthrough")
	}
	switch format {
	case "mp3":
		return append(args, "libmp3lame", "-b"+id, pick("192k", "128k", "80k"))
	case "m4a":
		return append(args, "aac", "-b"+id, pick("192k", "128k", "80k"))
	default:
		if s.Codec == "vorbis" {
			return append(args, "libvorbis", "-q"+id, pick("6", "4", "2"))
		}
		return append(args, "libopus", "-b"+id, pick("128k", "96k", "64k"))
	}
}

func audioFormat(format string) bool { return format == "mp3" || format == "m4a" || format == "ogg" }

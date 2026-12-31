package convert

import (
	"bytes"
	"math/bits"
)

func (m mediaFile) matchesContainer(path, format string) bool {
	if m.Format.Name != mediaDemuxer(format) {
		return false
	}
	brand := m.Format.Tags["major_brand"]
	switch format {
	case "mov":
		return brand == "qt  "
	case "m4a":
		return brand == "M4A " || brand == "M4B "
	case "mp4":
		switch brand {
		case "isom", "iso2", "iso3", "iso4", "iso5", "iso6", "iso7", "iso8", "iso9", "mp41", "mp42", "mp4v", "avc1", "3gp4", "3gp5", "3g2a", "dash":
			return true
		}
		return false
	case "webm", "mkv":
		// ffprobe reports the same format name for both EBML containers.
		// The header's DocType element distinguishes Matroska and WebM.
		header, err := readHeader(path, int(min(m.size, 4096)))
		return err == nil && ebmlContainer(header) == format
	}
	return true
}

// Walk the bounded EBML header, skipping opaque fields which can contain
// the DocType byte sequence themselves.
func ebmlContainer(header []byte) string {
	if !bytes.HasPrefix(header, []byte{0x1a, 0x45, 0xdf, 0xa3}) {
		return ""
	}
	data, _ := ebmlElement(header[4:])
	for len(data) > 0 {
		n := 1 + bits.LeadingZeros8(data[0])
		if n > 4 || n >= len(data) {
			return ""
		}
		id := data[:n]
		value, next := ebmlElement(data[n:])
		if bytes.Equal(id, []byte{0x42, 0x82}) {
			switch string(value) {
			case "webm":
				return "webm"
			case "matroska":
				return "mkv"
			default:
				return ""
			}
		}
		data = next
	}
	return ""
}

func ebmlElement(data []byte) (value, rest []byte) {
	if len(data) == 0 {
		return nil, nil
	}
	n := 1 + bits.LeadingZeros8(data[0])
	if n > 8 || n > len(data) {
		return nil, nil
	}
	size := uint64(data[0] & (0xff >> n))
	for _, b := range data[1:n] {
		size = size<<8 | uint64(b)
	}
	data = data[n:]
	if size > uint64(len(data)) {
		return nil, nil
	}
	return data[:size], data[size:]
}

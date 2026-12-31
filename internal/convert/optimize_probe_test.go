package convert

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

const optimizeMP4 = `{
"format":{"format_name":"mov,mp4,m4a,3gp,3g2,mj2","duration":"2","tags":{"major_brand":"isom","title":"test"}},
"streams":[{"index":0,"codec_type":"video","codec_name":"h264","pix_fmt":"yuv420p","width":1920,"height":1080,"nb_read_packets":"50","disposition":{"default":1}},
{"index":1,"codec_type":"audio","codec_name":"aac","channels":2,"sample_rate":"48000","nb_read_packets":"100","tags":{"language":"eng"},"disposition":{"default":1}}],
"chapters":[{"start_time":"0","end_time":"2","tags":{"title":"section"}}]}`

func probeFixture(t *testing.T) mediaFile {
	t.Helper()
	var media mediaFile
	if err := json.Unmarshal([]byte(optimizeMP4), &media); err != nil {
		t.Fatal(err)
	}
	return media
}

func TestOptimizeRejectsUnsupportedMedia(t *testing.T) {
	for _, test := range []struct {
		name       string
		change     func(*mediaFile)
		losslessOK bool
	}{
		{"over four hours", func(m *mediaFile) { m.Format.Duration = "14400.01" }, false},
		{"oversized height", func(m *mediaFile) { m.Streams[0].Height = 4321 }, false},
		{"above 1080p", func(m *mediaFile) { m.Streams[0].Height = 1081 }, true},
		{"wide", func(m *mediaFile) { m.Streams[0].Width = 1921 }, true},
		{"only cover", func(m *mediaFile) { m.Streams[0].Packets = "1"; m.Streams[0].Disposition["attached_pic"] = 1 }, false},
		{"unknown stream", func(m *mediaFile) { m.Streams[1].Kind = "data" }, false},
		{"multiple pictures", func(m *mediaFile) { m.Streams[0].Disposition["attached_pic"] = 1 }, false},
		{"empty audio", func(m *mediaFile) { m.Streams[1].Packets = "0" }, false},
		{"missing duration", func(m *mediaFile) { m.Format.Duration = "" }, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			m := probeFixture(t)
			test.change(&m)
			if (m.validate("mp4", false) == nil) != test.losslessOK || m.validate("mp4", true) == nil {
				t.Fatal("incorrect validation")
			}
		})
	}
}

func TestOptimizeFileBounds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large.mp4")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, MaxFileBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, err := (AVConverter{}).inspectMedia(t.Context(), path, "mp4", false); err != errMediaInput {
		t.Fatalf("oversize: %v", err)
	}
}

func TestOptimizeContainerIdentity(t *testing.T) {
	m := probeFixture(t)
	if !m.matchesContainer("", "mp4") || m.matchesContainer("", "mov") || m.matchesContainer("", "m4a") {
		t.Fatal("brand mismatch")
	}
	magic := "\x1a\x45\xdf\xa3"
	if ebmlContainer([]byte(magic+"\x87\x42\x82\x84webm")) != "webm" || ebmlContainer([]byte(magic+"\x87\x42\x82\x84web")) != "" {
		t.Fatal("bad EBML size check")
	}
	if ebmlContainer([]byte(magic+"\x89\xec\x87\x42\x82\x84webm")) != "" {
		t.Fatal("accepted DocType in padding")
	}
}

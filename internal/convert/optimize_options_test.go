package convert

import (
	"slices"
	"testing"
)

func TestValidateOptimize(t *testing.T) {
	for _, test := range []struct {
		name  string
		opts  map[string]any
		valid bool
	}{
		{"default", nil, true},
		{"lossless", map[string]any{"mode": "lossless"}, true},
		{"lossy", map[string]any{"mode": "lossy"}, true},
		{"light", map[string]any{"mode": "lossy", "level": "light"}, true},
		{"balanced", map[string]any{"mode": "lossy", "level": "balanced"}, true},
		{"strong", map[string]any{"mode": "lossy", "level": "strong"}, true},
		{"unknown mode", map[string]any{"mode": "LOSSY"}, false},
		{"missing mode", map[string]any{"level": "balanced"}, false},
		{"wrong type", map[string]any{"mode": []any{"lossy"}}, false},
		{"null", map[string]any{"mode": nil}, false},
		{"lossless level", map[string]any{"mode": "lossless", "level": "strong"}, false},
		{"unknown level", map[string]any{"mode": "lossy", "level": "bad"}, false},
		{"quality", map[string]any{"mode": "lossy", "quality": 81}, false},
		{"extra args", map[string]any{"-i": "file:/etc/passwd"}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, pair := range (OptimizeConverter{}).Pairs() {
				err := ValidateOptimize(pair.From, pair.To, test.opts)
				if (err == nil) != test.valid {
					t.Fatalf("%v: %v", pair, err)
				}
			}
		})
	}
	if ValidateOptimize("mp4", "mov", nil) == nil || ValidateOptimize("wav", "wav", nil) == nil {
		t.Fatal("invalid pair accepted")
	}
}

func TestOptimizeEncoderSelection(t *testing.T) {
	for _, test := range []struct{ name, format, codec, encoder string }{
		{"mp4", "mp4", "hevc", "libx264"}, {"webm", "webm", "vp9", "libvpx-vp9"},
		{"mp3", "mp3", "mp3", "libmp3lame"}, {"m4a", "m4a", "aac", "aac"},
		{"vorbis", "ogg", "vorbis", "libvorbis"}, {"opus", "ogg", "opus", "libopus"},
	} {
		t.Run(test.name, func(t *testing.T) {
			stream := mediaStream{Codec: test.codec, Kind: "audio"}
			if !audioFormat(test.format) {
				stream.Kind = "video"
			}
			preset := func(level string) []string { return stream.encoderArgs(test.format, level, 2) }
			base := preset("")
			if !slices.Contains(base, test.encoder) || !slices.Equal(base, preset("balanced")) || slices.Equal(base, preset("light")) || slices.Equal(base, preset("strong")) || slices.Equal(preset("light"), preset("strong")) {
				t.Fatalf("wrong preset %v", base)
			}
		})
	}
	audio := mediaStream{Kind: "audio"}
	cover := mediaStream{Kind: "video", Disposition: map[string]int{"attached_pic": 1}}
	if audio.encode("mp4") || cover.encode("mp4") || cover.encode("mp3") {
		t.Fatal("transcoding companion tracks")
	}
}

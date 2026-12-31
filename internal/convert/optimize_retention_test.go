package convert

import "testing"

func TestOptimizeDetectsLoss(t *testing.T) {
	source := probeFixture(t)
	cover := mediaStream{Kind: "video", Codec: "png", Disposition: map[string]int{"attached_pic": 1}, digest: "original image"}
	attachment := mediaStream{Kind: "attachment", Extra: "attachment hash"}
	source.Streams = append(source.Streams, cover, attachment)
	for _, test := range []struct {
		name   string
		change func(*mediaFile)
	}{
		{"lost audio", func(m *mediaFile) { m.Streams = m.Streams[:1] }},
		{"lost chapter", func(m *mediaFile) { m.Chapters = nil }},
		{"moved chapter", func(m *mediaFile) { m.Chapters[0].Start = "0.1" }},
		{"lost title", func(m *mediaFile) { m.Format.Tags = nil }},
		{"audio bytes", func(m *mediaFile) { m.Streams[1].digest = "changed" }},
		{"cover bytes", func(m *mediaFile) { m.Streams[2].digest = "changed" }},
		{"attachment bytes", func(m *mediaFile) { m.Streams[3].Extra = "changed" }},
		{"frames", func(m *mediaFile) { m.Streams[0].Packets = "49" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			dst := probeFixture(t)
			dst.Streams = append(dst.Streams, cover, attachment)
			test.change(&dst)
			if source.retained(dst, "mp4", true) {
				t.Fatal("accepted changed media")
			}
		})
	}
}

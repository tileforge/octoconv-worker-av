package convert

import "testing"

func TestOptimizeTransparency(t *testing.T) {
	for _, format := range []string{"", "yuva444p12le", "gbrapf32le", "rgba", "argb", "abgr", "bgra64be", "pal8", "ya16le", "vuya", "ayuv64le", "uyva"} {
		t.Run("format="+format, func(t *testing.T) {
			media := probeFixture(t)
			media.Streams[0].PixelFormat = format
			checkAlphaVideo(t, media, "mov")
		})
	}
	for _, format := range []string{"mkv", "webm"} {
		t.Run(format, func(t *testing.T) {
			media := probeFixture(t)
			media.Streams[0].Tags = map[string]string{"AlPhA_mOdE": "1"}
			checkAlphaVideo(t, media, format)
		})
	}
}

func checkAlphaVideo(t *testing.T, media mediaFile, format string) {
	t.Helper()
	if err := media.validate(format, false); err != nil {
		t.Fatalf("remux rejected: %v", err)
	}
	if err := media.validate(format, true); err == nil || err.Error() != "cannot preserve video transparency in lossy mode" {
		t.Fatalf("lossy validation: %v", err)
	}
}

func TestOptimizeTransparentCover(t *testing.T) {
	media := probeFixture(t)
	media.Streams = append(media.Streams, mediaStream{
		Kind: "video", Index: 2, Codec: "png", PixelFormat: "rgba", Width: 64, Height: 64,
		Disposition: map[string]int{"attached_pic": 1}, Packets: "1",
	})
	if err := media.validate("mp4", true); err != nil {
		t.Fatal(err)
	}
	media.Streams = media.Streams[1:]
	media.Streams[0].Index = 0
	media.Streams[1].Index = 1
	if err := media.validate("m4a", true); err != nil {
		t.Fatal(err)
	}
}

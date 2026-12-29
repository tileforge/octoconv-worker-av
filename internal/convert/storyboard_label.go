package convert

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func stamp(ms, duration int64) string {
	sec := ms / 1000
	if duration >= 3600000 {
		return fmt.Sprintf("%02d:%02d:%02d", sec/3600, sec/60%60, sec%60)
	}
	if duration < 60000 {
		return fmt.Sprintf("%02d:%02d.%03d", sec/60, sec%60, ms%1000)
	}
	return fmt.Sprintf("%02d:%02d", sec/60, sec%60)
}

var timestampFont = sync.OnceValues(func() (*opentype.Font, error) {
	return opentype.Parse(gomonobold.TTF)
})

func labelTime(img *image.RGBA, tile sheetTile, w, h int, duration int64) error {
	text := stamp(tile.TimeMS, duration)
	family, err := timestampFont()
	if err != nil {
		return err
	}
	size := min(36, max(12, int(math.Round(float64(w)*0.044))))
	face, err := opentype.NewFace(family, &opentype.FaceOptions{Size: float64(size), DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return err
	}
	defer face.Close()
	pad := max(3, size/3)
	x0 := tile.X + pad
	bottom := tile.Y + h - pad
	width := font.MeasureString(face, text).Ceil()
	metrics := face.Metrics()
	box := image.Rect(x0, bottom-metrics.Height.Ceil()-pad, x0+width+2*pad, bottom)
	draw.Draw(img, box, &image.Uniform{color.NRGBA{8, 16, 26, 219}}, image.Point{}, draw.Over)
	label := font.Drawer{
		Dst: img, Src: image.White, Face: face,
		Dot: fixed.P(x0+pad, box.Min.Y+pad/2+metrics.Ascent.Ceil()),
	}
	label.DrawString(text)
	return nil
}

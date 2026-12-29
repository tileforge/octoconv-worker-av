package convert

import (
	"context"
	"math"
	"strconv"
	"time"
)

// Rate the unpadded frame. White letterbox bars would otherwise make
// a black video look high-contrast.
const sampleWidth, sampleHeight = 160, 90

func frameScore(p []byte) float64 {
	if len(p) != sampleWidth*sampleHeight {
		return -1
	}
	var histogram [32]int
	var sum, square, edges float64
	for i, v := range p {
		histogram[v>>3]++
		x := float64(v)
		sum += x
		square += x * x
		if i < sampleWidth || i >= len(p)-sampleWidth || i%sampleWidth == 0 || i%sampleWidth == sampleWidth-1 {
			continue
		}
		d := 4*x - float64(p[i-1]) - float64(p[i+1]) - float64(p[i-sampleWidth]) - float64(p[i+sampleWidth])
		edges += math.Min(d*d, 6400)
	}
	count := float64(len(p))
	mean := sum / count
	variance := square/count - mean*mean
	sharpness := edges / count
	// A light slide with sharp text can have near-white average luminance.
	if ((mean < 12 || mean > 245) && variance < 180) || variance < 64 || sharpness < 12 {
		return -1
	}
	entropy := 0.0
	for _, n := range histogram {
		if n > 0 {
			p := float64(n) / count
			entropy -= p * math.Log2(p)
		}
	}
	return entropy + math.Log1p(sharpness)/2 + math.Sqrt(variance)/64
}

func (host AVConverter) posterTime(ctx context.Context, inPath string, src avSource) float64 {
	seconds := src.duration.Seconds()
	fallback := math.Min(avDefaultThumbnailTimecode, seconds/2)
	if seconds <= 0 {
		return 0
	}
	// Slow seeks or a broken index must leave the original render a chance.
	limit := 8 * time.Second
	if deadline, ok := ctx.Deadline(); ok {
		limit = min(limit, time.Until(deadline)/3)
	}
	sampling, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	best, score := fallback, -1.0
	for _, fraction := range []float64{0.50, 0.25, 0.75, 0.10, 0.90} {
		if sampling.Err() != nil {
			break
		}
		seek := seconds * fraction
		raw, err := host.exec(sampling, "ffmpeg", "-v", "error", "-nostdin", "-protocol_whitelist", "file,crypto",
			"-ss", strconv.FormatFloat(seek, 'f', -1, 64), "-i", "file:"+inPath,
			"-map", "0:"+strconv.Itoa(src.primary.index), "-frames:v", "1", "-threads", "1",
			"-vf", "scale=160:90:flags=area,format=gray", "-f", "rawvideo", "pipe:1")
		if err != nil {
			continue
		}
		if s := frameScore(raw); s > score {
			best, score = seek, s
		}
	}
	return best
}

package convert

import (
	"context"
	"errors"
	"math"
	"sort"
)

// A colour signature distinguishes equal-luminance cuts. Averaging blocks
// suppresses sensor noise and small cursor movements in screen recordings.
const (
	sampleBytes    = sampleWidth * sampleHeight * 3
	signatureBytes = 20 * 10 * 3
)

type sceneSample struct {
	colour [signatureBytes]byte
	score  float64
	delta  float64
}

func describeSample(rgb, gray []byte) sceneSample {
	var f sceneSample
	var sums [signatureBytes]int
	for i := range gray {
		j := i * 3
		gray[i] = byte((77*int(rgb[j]) + 150*int(rgb[j+1]) + 29*int(rgb[j+2])) >> 8)
		block := ((i/sampleWidth/9)*20 + (i % sampleWidth / 8)) * 3
		for c := range 3 {
			sums[block+c] += int(rgb[j+c])
		}
	}
	for i, sum := range sums {
		f.colour[i] = byte(sum / 72)
	}
	f.score = frameScore(gray)
	return f
}

// A recorder can expose a blank resize rectangle for a single frame
// before the page appears. Long straight edges alone can score highly.
// Restrict the check to the lead sample and require a subsequent hard cut.
func emptyLead(gray []byte) bool {
	corners := 0
	for i := sampleWidth + 1; i < len(gray); i++ {
		if i%sampleWidth == 0 {
			continue
		}
		a := int(gray[i]) - int(gray[i-1])
		b := int(gray[i]) - int(gray[i-sampleWidth])
		if max(a, -a) > 18 && max(b, -b) > 18 {
			corners++
			if corners >= 4 {
				return false
			}
		}
	}
	return true
}

func distance(a, b *sceneSample) float64 {
	d := 0
	for i, x := range a.colour {
		delta := int(x) - int(b.colour[i])
		d += max(delta, -delta)
	}
	return float64(d) / signatureBytes
}

func (host AVConverter) storyboardIndexes(ctx context.Context, input string, stream int, sample string, count int, o sheetOptions) ([]int, error) {
	raw, err := host.capture(ctx, input, stream, sample+",scale=160:90:flags=area", count, sampleBytes)
	if err != nil {
		return nil, err
	}
	frames := make([]sceneSample, len(raw)/sampleBytes)
	if len(frames) == 0 {
		return nil, errors.New("no video frames")
	}
	gray := make([]byte, sampleWidth*sampleHeight)
	var flatLead bool
	for i := range frames {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		frames[i] = describeSample(raw[i*sampleBytes:(i+1)*sampleBytes], gray)
		if i == 0 {
			flatLead = emptyLead(gray)
		}
		if i > 0 {
			frames[i].delta = distance(&frames[i], &frames[i-1])
		}
	}
	n := min(len(frames), o.columns*o.rows)
	if o.selection == "interval" {
		ids := make([]int, n)
		for i := range ids {
			ids[i] = (2*i + 1) * len(frames) / (2 * n)
		}
		return ids, nil
	}
	if flatLead && len(frames) > 1 && frames[1].delta >= 34 {
		frames[0].score = -1
	}
	return selectScenes(frames, n), nil
}

func selectScenes(frames []sceneSample, limit int) []int {
	var usable bool
	for i := range frames {
		if frames[i].score >= 0 {
			usable = true
			break
		}
	}
	var picks []int
	choose := func(start, end int) {
		winner := -1
		best := math.Inf(-1)
		for i := start; i < end; i++ {
			if usable && frames[i].score < 0 {
				continue
			}
			mid := math.Abs(float64(2*i+1-start-end)) / float64(end-start)
			s := frames[i].score - mid*0.65
			if s > best {
				winner, best = i, s
			}
		}
		if winner < 0 {
			return
		}
		// Keep only the first occurrence of a static slide.
		for _, prev := range picks {
			if distance(&frames[winner], &frames[prev]) < 0.5 {
				return
			}
		}
		picks = append(picks, winner)
	}
	start := 0
	for i := 1; i < len(frames); i++ {
		// For subtle cuts, compare against a local window. Comparing only
		// adjacent frames mistakes the cadence of a low-FPS clip for cuts.
		var background float64
		for j := max(1, i-3); j <= min(len(frames)-1, i+3); j++ {
			if j != i {
				background = max(background, frames[j].delta)
			}
		}
		delta := frames[i].delta
		if delta >= 34 || delta >= 4 && delta > 1.2*background {
			choose(start, i)
			start = i
		}
	}
	choose(start, len(frames))
	if limit == 1 {
		best := picks[0]
		for _, i := range picks[1:] {
			if frames[i].score > frames[best].score {
				best = i
			}
		}
		return []int{best}
	}
	if len(picks) > limit {
		// Uniformly cover the ordered scenes rather than favouring the intro.
		reduced := make([]int, limit)
		for i := range reduced {
			reduced[i] = picks[(i*(len(picks)-1)+(limit-1)/2)/(limit-1)]
		}
		return reduced
	}
	// A moving shot can be useful even in the absence of hard cuts. Fill
	// spare cells by greatest visual difference, without copying stills.
	nearest := make([]float64, len(frames))
	for i := range nearest {
		nearest[i] = math.Inf(1)
	}
	for cursor := 0; len(picks) < limit; {
		for ; cursor < len(picks); cursor++ {
			for i := range frames {
				nearest[i] = min(nearest[i], distance(&frames[i], &frames[picks[cursor]]))
			}
		}
		best := -1
		for i, d := range nearest {
			if d < 6 || usable && frames[i].score < 0 {
				continue
			}
			if best < 0 || d > nearest[best] {
				best = i
			}
		}
		if best < 0 {
			break
		}
		picks = append(picks, best)
	}
	sort.Ints(picks)
	return picks
}

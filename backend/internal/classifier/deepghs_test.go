package classifier

import (
	"image"
	"image/color"
	"math"
	"testing"
)

func TestPreprocessDeepGHSImage(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	// Top-left: transparent -> composited on white -> +1.0
	img.SetNRGBA(0, 0, color.NRGBA{R: 0, G: 0, B: 0, A: 0})
	// Top-right: pure red -> R=+1, G=-1, B=-1
	img.SetNRGBA(1, 0, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
	// Bottom-left: pure black -> -1.0
	img.SetNRGBA(0, 1, color.NRGBA{R: 0, G: 0, B: 0, A: 255})
	// Bottom-right: pure blue -> R=-1, G=-1, B=+1
	img.SetNRGBA(1, 1, color.NRGBA{R: 0, G: 0, B: 255, A: 255})

	chw, err := PreprocessDeepGHSImage(img, 2, 2)
	if err != nil {
		t.Fatalf("PreprocessDeepGHSImage failed: %v", err)
	}
	if len(chw) != 3*4 {
		t.Fatalf("expected 12 floats, got %d", len(chw))
	}

	assertNear := func(got, want float32, label string) {
		t.Helper()
		if math.Abs(float64(got-want)) > 1e-4 {
			t.Errorf("%s: got %f, want %f", label, got, want)
		}
	}
	// Pixel 0 (white)
	assertNear(chw[0], 1.0, "p0.R")
	assertNear(chw[4], 1.0, "p0.G")
	assertNear(chw[8], 1.0, "p0.B")
	// Pixel 1 (red)
	assertNear(chw[1], 1.0, "p1.R")
	assertNear(chw[5], -1.0, "p1.G")
	assertNear(chw[9], -1.0, "p1.B")
	// Pixel 2 (black)
	assertNear(chw[2], -1.0, "p2.R")
	assertNear(chw[6], -1.0, "p2.G")
	assertNear(chw[10], -1.0, "p2.B")
	// Pixel 3 (blue)
	assertNear(chw[3], -1.0, "p3.R")
	assertNear(chw[7], -1.0, "p3.G")
	assertNear(chw[11], 1.0, "p3.B")
}

func TestDecodeScoresProbabilitiesAndLogits(t *testing.T) {
	labels := []string{"anime", "real"}
	res, err := DecodeScores("deepghs/anime_real_cls/mobilenetv3_v1.4_dist", labels, []float32{0.12, 0.88})
	if err != nil {
		t.Fatalf("DecodeScores failed: %v", err)
	}
	if res.TopLabel != "real" || math.Abs(float64(res.TopScore-0.88)) > 1e-5 {
		t.Fatalf("unexpected result: %+v", res)
	}

	// Raw logits (negative values) should be softmax-normalized.
	logitRes, err := DecodeScores("test", labels, []float32{-2.0, 2.0})
	if err != nil {
		t.Fatalf("DecodeScores logits failed: %v", err)
	}
	if logitRes.TopLabel != "real" || logitRes.TopScore < 0.95 {
		t.Fatalf("unexpected softmax result: %+v", logitRes)
	}
	if math.Abs(float64(logitRes.Scores["anime"]+logitRes.Scores["real"]-1.0)) > 1e-4 {
		t.Fatalf("expected probabilities summing to 1, got %+v", logitRes.Scores)
	}
}

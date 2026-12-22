package classifier

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"math"
	"os"
	"path"
	"strings"
	"sync"

	ort "github.com/yalue/onnxruntime_go"
	xdraw "golang.org/x/image/draw"

	"github.com/yasamari/tan/backend/internal/ml"
)

const (
	defaultInputSize  = 384
	defaultInputName  = "input"
	defaultOutputName = "output"
)

var _ Classifier = (*DeepGHSClassifier)(nil)

type deepGHSMeta struct {
	Labels []string `json:"labels"`
	Name   string   `json:"name"`
}

// DeepGHSClassifier runs ONNX image classification models published in the DeepGHS ecosystem
// (e.g. deepghs/anime_real_cls, deepghs/anime_classification) on top of ml.Runtime and ml.Session.
type DeepGHSClassifier struct {
	runtime *ml.Runtime
	hub     *ml.HubClient
	cfg     ModelConfig
	logger  *slog.Logger

	initMu     sync.Mutex
	loaded     bool
	labels     []string
	inputName  string
	outputName string
	inputH     int
	inputW     int
	session    *ml.Session
}

// NewDeepGHSClassifier constructs a lazily-initialized DeepGHS ONNX classifier.
func NewDeepGHSClassifier(runtime *ml.Runtime, hub *ml.HubClient, cfg ModelConfig, logger *slog.Logger) *DeepGHSClassifier {
	if logger == nil {
		logger = slog.Default()
	}
	return &DeepGHSClassifier{
		runtime: runtime,
		hub:     hub,
		cfg:     cfg,
		logger:  logger,
	}
}

func (c *DeepGHSClassifier) ModelID() string {
	return c.cfg.FullID()
}

// Classify preprocesses img matching DeepGHS imgutils (_img_encode: white background, bilinear resize,
// CHW float32 normalized with mean=0.5, std=0.5), runs ONNX inference, and returns class scores.
func (c *DeepGHSClassifier) Classify(ctx context.Context, img image.Image) (*Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if img == nil {
		return nil, errors.New("image must not be nil")
	}
	if err := c.ensureLoaded(ctx); err != nil {
		return nil, err
	}

	c.initMu.Lock()
	labels := c.labels
	inName := c.inputName
	outName := c.outputName
	inH := c.inputH
	inW := c.inputW
	session := c.session
	c.initMu.Unlock()

	if session == nil || len(labels) == 0 {
		return nil, errors.New("classifier session is not initialized")
	}

	inputData, err := PreprocessDeepGHSImage(img, inW, inH)
	if err != nil {
		return nil, fmt.Errorf("preprocess image for %s: %w", c.ModelID(), err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	outputs, err := session.RunFloat(
		ctx,
		[]ml.FloatInput{
			{
				Name:  inName,
				Shape: ort.NewShape(1, 3, int64(inH), int64(inW)),
				Data:  inputData,
			},
		},
		[]ml.FloatOutput{
			{
				Name:  outName,
				Shape: ort.NewShape(1, int64(len(labels))),
			},
		},
	)
	if err != nil {
		return nil, fmt.Errorf("onnx inference (%s): %w", c.ModelID(), err)
	}

	return DecodeScores(c.ModelID(), labels, outputs[0])
}

func (c *DeepGHSClassifier) Shutdown() error {
	c.initMu.Lock()
	session := c.session
	c.session = nil
	c.loaded = false
	c.initMu.Unlock()

	if session != nil {
		return session.Shutdown()
	}
	return nil
}

func (c *DeepGHSClassifier) ensureLoaded(ctx context.Context) error {
	c.initMu.Lock()
	defer c.initMu.Unlock()

	if c.loaded && c.session != nil {
		return nil
	}
	if c.runtime == nil {
		return errors.New("onnx runtime is not configured")
	}
	if c.hub == nil {
		return errors.New("huggingface hub client is not configured")
	}
	if err := c.runtime.EnsureEnvironment(); err != nil {
		return fmt.Errorf("initialize onnxruntime: %w", err)
	}

	variant := strings.Trim(strings.TrimSpace(c.cfg.Variant), "/")
	metaFile := "meta.json"
	onnxFile := "model.onnx"
	if variant != "" {
		metaFile = path.Join(variant, "meta.json")
		onnxFile = path.Join(variant, "model.onnx")
	}

	paths, err := c.hub.DownloadFiles(
		ctx,
		ml.ModelRef{
			RepoID:   strings.TrimSpace(c.cfg.RepoID),
			Revision: strings.TrimSpace(c.cfg.Revision),
		},
		metaFile,
		onnxFile,
	)
	if err != nil {
		return fmt.Errorf("fetch classifier files (%s): %w", c.ModelID(), err)
	}

	labels, err := loadMetaLabels(paths[0])
	if err != nil {
		return fmt.Errorf("load classifier meta (%s): %w", c.ModelID(), err)
	}

	inName, outName, inH, inW, err := inspectClassifierIO(paths[1])
	if err != nil {
		return fmt.Errorf("inspect classifier onnx io (%s): %w", c.ModelID(), err)
	}

	session, err := c.runtime.NewSession(paths[1], []string{inName}, []string{outName})
	if err != nil {
		return fmt.Errorf("create classifier onnx session (%s): %w", c.ModelID(), err)
	}

	c.labels = labels
	c.inputName = inName
	c.outputName = outName
	c.inputH = inH
	c.inputW = inW
	c.session = session
	c.loaded = true

	c.logger.Info(
		"loaded deepghs classifier",
		"model_id", c.ModelID(),
		"revision", c.cfg.Revision,
		"input", inName,
		"output", outName,
		"size", fmt.Sprintf("%dx%d", inW, inH),
		"labels", labels,
	)
	return nil
}

func loadMetaLabels(metaPath string) ([]string, error) {
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		return nil, err
	}
	var meta deepGHSMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, err
	}
	if len(meta.Labels) == 0 {
		return nil, errors.New("meta.json contains no labels")
	}
	return meta.Labels, nil
}

func inspectClassifierIO(modelPath string) (inName, outName string, inH, inW int, err error) {
	inputs, outputs, err := ort.GetInputOutputInfo(modelPath)
	if err != nil {
		return "", "", 0, 0, err
	}
	if len(inputs) == 0 || len(outputs) == 0 {
		return "", "", 0, 0, errors.New("onnx model missing inputs or outputs")
	}

	inInfo := inputs[0]
	inName = inInfo.Name
	if inName == "" {
		inName = defaultInputName
	}
	inH, inW = defaultInputSize, defaultInputSize
	if len(inInfo.Dimensions) == 4 {
		if inInfo.Dimensions[2] > 0 {
			inH = int(inInfo.Dimensions[2])
		}
		if inInfo.Dimensions[3] > 0 {
			inW = int(inInfo.Dimensions[3])
		}
	}

	outName = outputs[0].Name
	for _, o := range outputs {
		if o.Name == defaultOutputName {
			outName = o.Name
			break
		}
	}
	if outName == "" {
		outName = defaultOutputName
	}
	return inName, outName, inH, inW, nil
}

// PreprocessDeepGHSImage matches imgutils.generic.classify._img_encode:
// composites transparency over white, resizes bilinearly to width x height,
// and outputs CHW float32 normalized with mean=0.5, std=0.5.
func PreprocessDeepGHSImage(img image.Image, width, height int) ([]float32, error) {
	if img == nil {
		return nil, errors.New("image must not be nil")
	}
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("invalid target dimensions %dx%d", width, height)
	}
	bounds := img.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return nil, fmt.Errorf("invalid source image dimensions %dx%d", bounds.Dx(), bounds.Dy())
	}

	dstRect := image.Rect(0, 0, width, height)
	canvas := image.NewRGBA(dstRect)
	xdraw.Draw(canvas, dstRect, image.White, image.Point{}, xdraw.Src)
	xdraw.BiLinear.Scale(canvas, dstRect, img, bounds, xdraw.Over, nil)

	pixelCount := width * height
	chw := make([]float32, 3*pixelCount)
	planeG := pixelCount
	planeB := 2 * pixelCount
	pix := canvas.Pix

	const invHalfScale = float32(1.0 / 127.5)
	for i := 0; i < pixelCount; i++ {
		off := i * 4
		chw[i] = float32(pix[off])*invHalfScale - 1.0
		chw[planeG+i] = float32(pix[off+1])*invHalfScale - 1.0
		chw[planeB+i] = float32(pix[off+2])*invHalfScale - 1.0
	}
	return chw, nil
}

// DecodeScores converts raw ONNX output probabilities (or logits if unnormalized) into a Result.
func DecodeScores(modelID string, labels []string, raw []float32) (*Result, error) {
	if len(labels) == 0 {
		return nil, errors.New("labels must not be empty")
	}
	if len(raw) != len(labels) {
		return nil, fmt.Errorf("output length %d does not match label count %d", len(raw), len(labels))
	}

	probs := normalizeProbabilities(raw)
	scores := make(map[string]float32, len(labels))
	topLabel := labels[0]
	topScore := probs[0]
	for i, label := range labels {
		score := probs[i]
		scores[label] = score
		if score > topScore {
			topLabel = label
			topScore = score
		}
	}

	return &Result{
		ModelID:  modelID,
		TopLabel: topLabel,
		TopScore: topScore,
		Scores:   scores,
	}, nil
}

func normalizeProbabilities(raw []float32) []float32 {
	out := make([]float32, len(raw))
	allNonNegative := true
	var sum float64
	for _, v := range raw {
		if v < 0 || math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			allNonNegative = false
		}
		sum += float64(v)
	}
	if allNonNegative && sum > 0.98 && sum < 1.02 {
		copy(out, raw)
		return out
	}

	// Apply numerically stable softmax if the model emitted raw logits.
	maxVal := float64(raw[0])
	for _, v := range raw[1:] {
		if float64(v) > maxVal {
			maxVal = float64(v)
		}
	}
	var denom float64
	exps := make([]float64, len(raw))
	for i, v := range raw {
		e := math.Exp(float64(v) - maxVal)
		exps[i] = e
		denom += e
	}
	if denom == 0 {
		return out
	}
	for i, e := range exps {
		out[i] = float32(e / denom)
	}
	return out
}

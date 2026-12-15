package bankspace

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"
	"sync"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
)

const (
	visionProbePrompt    = "请确认图片可见，并只回复 OK。"
	visionProbeMaxTokens = 512
)

var visionProbeImage = sync.OnceValue(buildVisionProbeImage)

func buildVisionProbeImage() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{R: 48, G: 120, B: 216, A: 255}), image.Point{}, draw.Src)
	var buf bytes.Buffer
	if png.Encode(&buf, img) != nil {
		return nil
	}
	return buf.Bytes()
}

func visionProbeMessage() api.Message {
	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(visionProbeImage())
	return api.Message{
		Role: "user",
		MultiContent: []api.MessageContentPart{
			{Type: "text", Text: visionProbePrompt},
			{Type: "image_url", ImageURL: &api.ImageURL{URL: dataURI, Detail: "auto"}},
		},
	}
}

func (s *Service) probeVisionModel(ctx context.Context, model *types.Model) bool {
	if model == nil || s.models == nil || ctx.Err() != nil {
		return false
	}
	client, err := s.models.GetVLMModel(ctx, model.ID)
	if err != nil || client == nil {
		return false
	}
	reply, err := client.Predict(api.WithRequiredImages(ctx), [][]byte{visionProbeImage()}, visionProbePrompt)
	return err == nil && ctx.Err() == nil && strings.TrimSpace(reply) != ""
}

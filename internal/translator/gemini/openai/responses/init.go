package responses

import (
	"context"

	. "github.com/gemmux/cpa-translator/internal/constant"
	"github.com/gemmux/cpa-translator/internal/interfaces"
	"github.com/gemmux/cpa-translator/internal/translator/translator"
	sdktranslator "github.com/gemmux/cpa-translator/sdk/translator"
)

func init() {
	sdktranslator.RegisterRequestEnvelope(sdktranslator.FormatOpenAIResponse, sdktranslator.FormatGemini, func(ctx context.Context, req sdktranslator.RequestEnvelope) sdktranslator.RequestEnvelope {
		req.Body, req.Err = convertOpenAIResponsesRequestToGemini(ctx, req.Model, req.Body, req.Stream)
		return req
	})
	translator.Register(
		OpenaiResponse,
		Gemini,
		nil,
		interfaces.TranslateResponse{
			Stream:    ConvertGeminiResponseToOpenAIResponses,
			NonStream: ConvertGeminiResponseToOpenAIResponsesNonStream,
		},
	)
}

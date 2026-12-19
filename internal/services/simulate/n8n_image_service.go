package simulate

import (
	"context"
	"fmt"
	"log/slog"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/simulateerrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/types"
)

// n8nImageQuestionID and n8nImageQuestionText ask the person before the pinned n8n image is downloaded.
const (
	n8nImageQuestionID   = "simulate.n8n_image_download"
	n8nImageQuestionText = "Forge checks n8n workflows in the n8n image %s, and it is not on this computer. Download it now? It is about 2 GB and needs the internet; without it the n8n checks cannot run."
)

type n8nImageService struct {
	installer     types.N8nImageInstaller
	intentService types.IntentService
	logger        *slog.Logger
}

// NewN8nImageService builds the service that offers to download the pinned n8n image.
func NewN8nImageService(installer types.N8nImageInstaller, intentService types.IntentService, logger *slog.Logger) types.N8nImageService {
	return &n8nImageService{installer: installer, intentService: intentService, logger: logger}
}

// OfferImageDownload asks the person, for an n8n project whose pinned image is missing, whether to download it, and
// downloads it on yes. Without a person, for another framework, without docker or with the image present it does
// nothing: the checks then report "not checked" as before.
func (service *n8nImageService) OfferImageDownload(ctx context.Context, prompter types.Prompter) error {
	// 1. Only a person can say yes, and only an n8n project with a missing image needs it.
	if !prompteradapters.AsksPerson(prompter) || !service.isN8nProject() || !service.installer.ImageMissing(ctx) {
		return nil
	}
	// 2. Ask once.
	question := sharedmodels.Question{ID: n8nImageQuestionID, Kind: sharedmodels.QuestionKindConfirm,
		Text: formatImageQuestion(service.installer.ImageName()), Default: sharedmodels.ConfirmAnswerYes, Recommended: sharedmodels.ConfirmAnswerYes}
	answer, err := prompter.Ask(question)
	if err != nil {
		return err
	}
	if len(answer.Values) != 1 || answer.Values[0] != sharedmodels.ConfirmAnswerYes {
		service.logger.Info("the person chose not to download the n8n image")
		return nil
	}
	// 3. Download it.
	if err := service.installer.PullImage(ctx); err != nil {
		service.logger.Error("downloading the n8n image failed", "image", service.installer.ImageName(), "error", err)
		return simulateerrors.NewErrN8nImageDownloadFailed(service.installer.ImageName(), err)
	}
	service.logger.Info("downloaded the n8n image", "image", service.installer.ImageName())
	return nil
}

// formatImageQuestion writes the download question for the image.
func formatImageQuestion(image string) string {
	return fmt.Sprintf(n8nImageQuestionText, image)
}

// isN8nProject reports whether the signed intent targets n8n; an unreadable intent counts as not n8n.
func (service *n8nImageService) isN8nProject() bool {
	intent, err := service.intentService.GetIntent()
	if err != nil || intent == nil {
		return false
	}
	framework, err := intake.FrameworkOf(intent)
	return err == nil && framework == intakemodels.FrameworkN8n
}

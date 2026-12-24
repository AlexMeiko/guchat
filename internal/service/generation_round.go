package service

import (
	"context"

	"github.com/AlexMeiko/guchat/internal/entity"
	"github.com/AlexMeiko/guchat/internal/repository"
)

type GenerationRoundService struct {
	generationRoundRepo *repository.GenerationRoundRepository
}

func NewGenerationRoundService(generationRoundRepo *repository.GenerationRoundRepository) *GenerationRoundService {
	return &GenerationRoundService{generationRoundRepo: generationRoundRepo}
}

func (s *GenerationRoundService) ListByAssistantMessageID(
	ctx context.Context,
	assistantMessageID string,
) ([]entity.GenerationRound, error) {
	return s.generationRoundRepo.ListByAssistantMessageID(ctx, assistantMessageID)
}

func (s *GenerationRoundService) ListByAssistantMessageIDs(
	ctx context.Context,
	assistantMessageIDs []string,
) ([]entity.GenerationRound, error) {
	return s.generationRoundRepo.ListByAssistantMessageIDs(ctx, assistantMessageIDs)
}

func (s *GenerationRoundService) DeleteByAssistantMessageID(
	ctx context.Context,
	assistantMessageID string,
) error {
	return s.generationRoundRepo.DeleteByAssistantMessageID(ctx, assistantMessageID)
}

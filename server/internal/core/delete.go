package core

import (
	"errors"

	"github.com/orbipin/orbipin/server/internal/apperr"
	"github.com/orbipin/orbipin/server/internal/store"
)

func (s *Service) DeleteCard(id string) error {
	return s.cardDeleted(s.Store.DeleteCard(id))
}

func (s *Service) DeleteWidgetCard(id string) error {
	return s.cardDeleted(s.Store.DeleteWidgetCard(id))
}

func (s *Service) cardDeleted(err error) error {
	switch {
	case errors.Is(err, store.ErrProgramCard):
		return apperr.Conflict("program_card", "manage this card through its program")
	case errors.Is(err, store.ErrCardNotFound):
		return apperr.NotFound("card_not_found", "card not found")
	case err != nil:
		return err
	}
	s.cardsChanged()
	return nil
}

func (s *Service) DeleteProgram(id string) error {
	_, err := s.Store.DeleteProgram(id)
	if errors.Is(err, store.ErrProgramNotFound) {
		return apperr.NotFound("program_not_found", "program not found")
	}
	if err != nil {
		return err
	}
	s.cardsChanged()
	s.publish(map[string]any{"type": "program.deleted", "programId": id})
	s.RequestsChanged()
	return nil
}

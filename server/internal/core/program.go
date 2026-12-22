package core

import (
	"errors"
	"regexp"
	"strings"

	"github.com/orbipin/orbipin/server/internal/apperr"
	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/store"
)

const MaxSourceBytes = 64 * 1024

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,63}$`)
var secretPattern = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)
var hostPattern = regexp.MustCompile(`^\.?[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)

func validatePermissions(p model.Permissions) (model.Permissions, error) {
	p = p.Normalize()
	for _, h := range p.HTTP {
		if h == "*" || !hostPattern.MatchString(h) {
			return p, apperr.BadRequest("invalid_permissions", "invalid http host %q (use host or .suffix, wildcards and schemes are not allowed)", h)
		}
	}
	for _, sec := range p.Secrets {
		if !secretPattern.MatchString(sec) {
			return p, apperr.BadRequest("invalid_permissions", "invalid secret name %q", sec)
		}
	}
	return p, nil
}

// A patch omits fields it should leave alone. Both create and update run
// supplied fields through the same validation and trigger normalization.
func (s *Service) programPatch(in model.ProgramInput, now int64) (store.UpdateProgramData, error) {
	data := store.UpdateProgramData{
		Enabled: in.Enabled, Source: in.Source, Name: in.Name,
		DisplayName: in.DisplayName, Symbol: in.Symbol, Behaviors: in.Behaviors, Actions: in.Actions,
	}
	if err := in.ValidateMetadata(); err != nil {
		return data, apperr.BadRequest("invalid_metadata", "%v", err)
	}
	if in.ExpectedUpdatedAt != nil {
		ms, err := model.ParseTime(*in.ExpectedUpdatedAt)
		if err != nil {
			return data, apperr.BadRequest("invalid_timestamp", "expectedUpdatedAt must be an RFC 3339 timestamp")
		}
		data.ExpectedUpdatedAt = &ms
	}
	if in.Name != nil && !namePattern.MatchString(*in.Name) {
		return data, apperr.BadRequest("invalid_name", "name must match [a-z0-9][a-z0-9-]{1,63}")
	}
	if in.Source != nil {
		if strings.TrimSpace(*in.Source) == "" {
			return data, apperr.BadRequest("invalid_source", "source cannot be empty")
		}
		if len(*in.Source) > MaxSourceBytes {
			return data, apperr.BadRequest("invalid_source", "source exceeds %d bytes", MaxSourceBytes)
		}
	}
	if in.Permissions != nil {
		perms, err := validatePermissions(*in.Permissions)
		if err != nil {
			return data, err
		}
		data.Permissions = &perms
	}
	if in.Triggers != nil {
		if s.Store.Hosted() && len(*in.Triggers) > store.MaxTriggers {
			return data, apperr.New(400, "trigger_limit", store.ErrTriggerLimit.Error())
		}
		triggers, err := normalizeTriggers(*in.Triggers, now)
		if err != nil {
			return data, err
		}
		if s.Store.Hosted() {
			for _, t := range triggers {
				if t.Kind == "cron" && cronTooFrequent(t.Config, store.MinIntervalSeconds) {
					return data, apperr.BadRequest("invalid_trigger", "cron triggers must fire at most once every %d seconds", store.MinIntervalSeconds)
				}
			}
		}
		data.Triggers = &triggers
	}
	return data, nil
}

func (s *Service) CreateProgram(in model.ProgramInput) (*model.ProgramDetail, error) {
	return s.CreateProgramForCaller(in, false)
}

func (s *Service) CreateProgramForCaller(in model.ProgramInput, agent bool) (*model.ProgramDetail, error) {
	data, err := s.prepareProgram(in)
	if err != nil {
		return nil, err
	}
	data.CreationPath = "manual"
	if agent {
		data.CreationPath = "agent"
	}
	return s.programResult(s.Store.CreateProgram(data))
}

func (s *Service) prepareProgram(in model.ProgramInput) (store.CreateProgramData, error) {
	if in.Name == nil {
		return store.CreateProgramData{}, apperr.BadRequest("invalid_name", "name is required")
	}
	if in.Source == nil {
		return store.CreateProgramData{}, apperr.BadRequest("invalid_source", "source is required")
	}
	patch, err := s.programPatch(in, s.now())
	if err != nil {
		return store.CreateProgramData{}, err
	}
	data := store.CreateProgramData{
		Name: *patch.Name, Source: *patch.Source, Permissions: model.DefaultPermissions(), Enabled: true,
		Metadata: patch.ApplyMetadata(model.ProgramMetadata{}),
	}
	if patch.Enabled != nil {
		data.Enabled = *patch.Enabled
	}
	if patch.Permissions != nil {
		data.Permissions = *patch.Permissions
	}
	if patch.Triggers != nil {
		data.Triggers = *patch.Triggers
	}
	return data, nil
}

func (s *Service) UpdateProgram(id string, in model.ProgramInput) (*model.ProgramDetail, error) {
	patch, err := s.programPatch(in, s.now())
	if err != nil {
		return nil, err
	}
	result, err := s.programResult(s.Store.UpdateProgram(id, patch))
	if err == nil && (patch.Source != nil || patch.Permissions != nil || (patch.Enabled != nil && !*patch.Enabled)) {
		s.RequestsChanged()
	}
	return result, err
}

func (s *Service) programResult(detail *model.ProgramDetail, err error) (*model.ProgramDetail, error) {
	if err != nil {
		return nil, programError(err)
	}
	s.broadcastProgram(detail.ID, detail.LatestVersion)
	return detail, nil
}

func programError(err error) error {
	switch {
	case errors.Is(err, store.ErrTriggerLimit):
		return apperr.New(400, "trigger_limit", err.Error())
	case errors.Is(err, store.ErrIntervalLimit):
		return apperr.New(400, "invalid_trigger", err.Error())
	case errors.Is(err, store.ErrProgramLimit):
		return apperr.New(409, "program_limit", err.Error())
	case errors.Is(err, store.ErrScheduleLimit):
		return apperr.New(409, "schedule_limit", err.Error())
	case errors.Is(err, store.ErrProgramNotFound):
		return apperr.NotFound("program_not_found", "program not found")
	case errors.Is(err, store.ErrProgramChanged):
		return apperr.Conflict("version_changed", "program was edited by another client")
	case errors.Is(err, store.ErrNameTaken):
		return apperr.Conflict("name_taken", "program name already exists")
	}
	return err
}

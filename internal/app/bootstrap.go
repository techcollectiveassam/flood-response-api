package app

import (
	"github.com/techcollectiveassam/flood-response-api/internal/app/affectedarea"
	"github.com/techcollectiveassam/flood-response-api/internal/app/auth"
	"github.com/techcollectiveassam/flood-response-api/internal/app/commandcenter"
	"github.com/techcollectiveassam/flood-response-api/internal/app/disaster"
	"github.com/techcollectiveassam/flood-response-api/internal/app/reliefrequest"
	"github.com/techcollectiveassam/flood-response-api/internal/app/sos"
)

// Features holds the entry points for the application's feature modules.
type Features struct {
	Auth          *auth.Module
	AffectedArea  *affectedarea.Module
	Disaster      *disaster.Module
	SOS           *sos.Module
	CommandCenter *commandcenter.Module
	ReliefRequest *reliefrequest.Module
}

func NewFeatures(application *Application) *Features {
	return &Features{
		Auth: auth.New(
			application.DB,
			application.Config.Auth,
			application.Config.Mailer,
		),
		AffectedArea: affectedarea.New(
			application.DB,
			application.Config,
		),
		Disaster: disaster.New(
			application.DB,
		),
		SOS: sos.New(
			application.DB,
			application.Config,
		),
		CommandCenter: commandcenter.New(
			application.DB,
		),
		ReliefRequest: reliefrequest.New(
			application.DB,
		),
	}
}

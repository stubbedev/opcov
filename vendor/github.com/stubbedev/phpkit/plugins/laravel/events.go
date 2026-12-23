package laravel

import (
	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/plugins/extension"
	"github.com/stubbedev/phpkit/types"
)

const (
	registerModelEvent = "registerModelEvent"
	eventRetrieved     = "retrieved"
	eventSaving        = "saving"
	eventSaved         = "saved"
	eventUpdating      = "updating"
	eventUpdated       = "updated"
	eventCreating      = "creating"
	eventCreated       = "created"
	eventReplicating   = "replicating"
	eventDeleting      = "deleting"
	eventDeleted       = "deleted"
	eventSoftDeleted   = "softDeleted"
	eventRestoring     = "restoring"
	eventRestored      = "restored"
	eventForceDeleting = "forceDeleting"
	eventForceDeleted  = "forceDeleted"
)

const (
	eventCallbackArg = iota
	registeredCallbackArg
)

func modelEventClosures() []extension.ClosureParams {
	return []extension.ClosureParams{
		{On: append(
			extension.Callees(classModel, eventRetrieved, eventSaving, eventSaved, eventUpdating, eventUpdated, eventCreating, eventCreated,
				eventReplicating, eventDeleting, eventDeleted),
			extension.Callees(softDeletesTrait, eventSoftDeleted, eventRestoring, eventRestored, eventForceDeleting, eventForceDeleted)...,
		), Of: changedModel(eventCallbackArg)},
		{On: extension.Callees(classModel, registerModelEvent), Of: changedModel(registeredCallbackArg)},
	}
}

func changedModel(callback int) func(analyzer.Call, int) ([]types.Type, bool) {
	return func(c analyzer.Call, arg int) ([]types.Type, bool) {
		if arg != callback {
			return nil, false
		}
		return []types.Type{c.Arena.Named(c.Callee.Class, types.Exact)}, true
	}
}

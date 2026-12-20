package consumers

import "github.com/stubbedev/opcov/internal/index"

const (
	classShouldQueue         = `Illuminate\Contracts\Queue\ShouldQueue`
	classShouldBeUnique      = `Illuminate\Contracts\Queue\ShouldBeUnique`
	classPreparesForDispatch = `Illuminate\Contracts\Queue\PreparesForDispatch`
	classBusDispatchable     = `Illuminate\Foundation\Bus\Dispatchable`
	classEventDispatchable   = `Illuminate\Foundation\Events\Dispatchable`
	classMailable            = `Illuminate\Mail\Mailable`
	classNotification        = `Illuminate\Notifications\Notification`
	classShouldBroadcast     = `Illuminate\Contracts\Broadcasting\ShouldBroadcast`
	classCommand             = `Illuminate\Console\Command`
	classIsolatable          = `Illuminate\Contracts\Console\Isolatable`
	classPromptsForInput     = `Illuminate\Contracts\Console\PromptsForMissingInput`
	classArtisan             = `Illuminate\Support\Facades\Artisan`
	classScheduleFacade      = `Illuminate\Support\Facades\Schedule`
	classSchedule            = `Illuminate\Console\Scheduling\Schedule`
	classConsoleKernel       = `Illuminate\Contracts\Console\Kernel`
	classInteractsConsole    = `Illuminate\Foundation\Testing\Concerns\InteractsWithConsole`
	classDispatcher          = `Illuminate\Contracts\Events\Dispatcher`
	classEventFacade         = `Illuminate\Support\Facades\Event`
	classEventProvider       = `Illuminate\Foundation\Support\Providers\EventServiceProvider`
	classRelation            = `Illuminate\Database\Eloquent\Relations\Relation`
	classObservedBy          = `Illuminate\Database\Eloquent\Attributes\ObservedBy`
	classAsCommand           = `Symfony\Component\Console\Attribute\AsCommand`

	templateModel   = "TModel"
	templateRelated = "TRelatedModel"

	methodHandle    = "handle"
	methodInvoke    = "__invoke"
	methodSubscribe = "subscribe"
	methodObserve   = "observe"
	methodListen    = "listen"

	propertyDispatchesEvents = "dispatchesEvents"
	propertySignature        = "signature"
	propertyName             = "name"
	propertyListen           = "listen"
	propertySubscribe        = "subscribe"

	functionEvent = "event"

	prefixBoot       = "boot"
	prefixInitialize = "initialize"
	prefixScope      = "scope"
	handlerSeparator = "@"
	eventWildcard    = "*"
	signatureEnd     = "{"
)

var (
	wrappedJobs = []string{classMailable, classNotification, classShouldBroadcast}

	jobHooks = []hooked{
		{members: []string{methodHandle}},
		{requires: []string{classShouldQueue}, members: []string{
			"failed", "middleware", "displayName", "tries", "backoff", "retryUntil", "queue",
			"messageGroup", "deduplicationId", "debounceId", "debounceVia",
		}},
		{requires: []string{classShouldBeUnique}, members: []string{"displayName", "uniqueId", "uniqueFor", "uniqueVia"}},
		{requires: []string{classPreparesForDispatch}, members: []string{"prepareForDispatch"}},
	}

	listenerHooks = []hooked{{members: []string{
		"shouldQueue", "viaConnection", "viaQueue", "withDelay", "backoff", "retryUntil", "tries", "messageGroup",
		"deduplicator", "deduplicationId", "middleware", "debounceId", "debounceVia", "failed",
	}}}

	commandHooks = []hooked{
		{members: []string{methodHandle, "isHidden", "initialize", "interact"}},
		{requires: []string{classIsolatable}, members: []string{"isolatableId", "isolationLockExpiresAt"}},
		{requires: []string{classPromptsForInput}, members: []string{"promptForMissingArgumentsUsing", "afterPromptingForMissingArguments"}},
	}

	creators = []creator{
		{used: classBusDispatchable},
		{used: classEventDispatchable, names: eventChannel, naming: true},
	}

	callers = []caller{
		{channel: commandChannel, class: classArtisan, methods: []string{"call", "queue"}},
		{channel: commandChannel, class: classScheduleFacade, methods: []string{"command"}},
		{channel: commandChannel, class: classCommand, methods: []string{"call", "callSilent", "callSilently"}},
		{channel: commandChannel, class: classConsoleKernel, methods: []string{"call", "queue"}},
		{channel: commandChannel, class: classSchedule, methods: []string{"command"}},
		{channel: commandChannel, class: classInteractsConsole, methods: []string{"artisan"}},
		{channel: eventChannel, function: functionEvent},
		{channel: eventChannel, class: classDispatcher, methods: []string{"dispatch", "until"}},
		{channel: eventChannel, class: classEventFacade, methods: []string{"dispatch", "until"}},
		{channel: jobChannel, class: classSchedule, methods: []string{"job"}},
		{channel: jobChannel, class: classScheduleFacade, methods: []string{"job"}},
	}

	creating = modelCalls{
		instance: []string{"save", "saveOrFail", "push"},
		query:    []string{"create", "forceCreate", "firstOrCreate", "updateOrCreate", "createOrFirst", "createMany", "save", "saveMany"},
	}
	updating = modelCalls{
		instance: []string{"save", "saveOrFail", "update", "updateOrFail", "push", "touch", "increment", "decrement"},
		query:    []string{"updateOrCreate", "save", "saveMany"},
	}
	deleting      = modelCalls{instance: []string{"delete", "deleteOrFail", "forceDelete"}, query: []string{"destroy"}}
	forceDeleting = modelCalls{instance: []string{"forceDelete"}, query: []string{"forceDestroy"}}
	restoring     = modelCalls{instance: []string{"restore"}}
	replicating   = modelCalls{instance: []string{"replicate"}}
	retrieved     = modelCalls{instance: []string{"refresh"}, query: retrieving}

	modelEvents = []modelEvent{
		{"retrieved", []modelCalls{retrieved}},
		{"creating", []modelCalls{creating}},
		{"created", []modelCalls{creating}},
		{"updating", []modelCalls{updating}},
		{"updated", []modelCalls{updating}},
		{"saving", []modelCalls{creating, updating}},
		{"saved", []modelCalls{creating, updating}},
		{"deleting", []modelCalls{deleting}},
		{"deleted", []modelCalls{deleting}},
		{"trashed", []modelCalls{deleting}},
		{"forceDeleting", []modelCalls{forceDeleting}},
		{"forceDeleted", []modelCalls{forceDeleting}},
		{"restoring", []modelCalls{restoring}},
		{"restored", []modelCalls{restoring}},
		{"replicating", []modelCalls{replicating}},
	}

	retrieving = []string{
		"all", "get", "first", "firstOrFail", "firstOr", "firstWhere", "firstOrNew", "firstOrCreate", "updateOrCreate",
		"createOrFirst", "find", "findOrFail", "findOr", "findMany", "findSole", "findOrNew", "sole", "cursor", "lazy",
		"lazyById", "lazyByIdDesc", "chunk", "chunkById", "chunkByIdDesc", "chunkMap", "each", "eachById", "paginate",
		"simplePaginate", "cursorPaginate", "getModels", "getResults",
	}

	relationDefinitions = []string{
		"hasOne", "hasMany", "belongsTo", "belongsToMany", "morphOne", "morphMany", "morphToMany", "morphedByMany",
		"hasOneThrough", "hasManyThrough",
	}

	modelBooting = []string{"boot", "booting", "booted"}

	queriedTemplates = []queried{{ancestor: index.EloquentBuilder, template: templateModel}, {ancestor: classRelation, template: templateRelated}}
)

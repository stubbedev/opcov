package consumers

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/stubbedev/opcov/internal/index"
)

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
	methodSubscribe = "subscribe"
	methodObserve   = "observe"
	methodListen    = "listen"

	propertyDispatchesEvents = "dispatchesEvents"
	propertySignature        = "signature"
	propertyName             = "name"
	propertyListen           = "listen"
	propertySubscribe        = "subscribe"
	propertyObservers        = "observers"
	eloquentBoot             = `Illuminate\Database\Eloquent\Attributes\Boot`
	eloquentInitialize       = `Illuminate\Database\Eloquent\Attributes\Initialize`
	eloquentEvent            = "eloquent."
	eloquentEventSeparator   = ": "

	functionEvent = "event"

	prefixBoot       = "boot"
	prefixInitialize = "initialize"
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
		{requires: []string{classShouldBeUnique}, members: []string{"displayName"}},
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

	commandSettings = []hooked{
		{members: []string{propertySignature, propertyName, "description", "help", "hidden", "aliases"}},
		{requires: []string{classIsolatable}, members: []string{"isolated", "isolatedExitCode"}},
	}

	creators = []creator{
		{used: classBusDispatchable},
		{used: classEventDispatchable, names: eventChannel, naming: true},
	}

	callers = append([]caller{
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
	}, viewCallers...)

	creating = modelCalls{
		instance: []string{"save", "saveOrFail", "push"},
		query:    []string{methodCreate, "forceCreate", "firstOrCreate", "updateOrCreate", "createOrFirst", "createMany", "save", "saveMany"},
	}
	updating = modelCalls{
		instance: []string{"save", "saveOrFail", "update", "updateOrFail", "push", methodTouch, "increment", "decrement"},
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

	relationDefinitions = slices.Concat(index.RelationsToOne, index.RelationsToMany)

	modelBooting = []string{"boot", "booting", "booted"}

	builderModels    = queried{ancestor: index.EloquentBuilder, template: templateModel}
	relationModels   = queried{ancestor: classRelation, template: templateRelated}
	queriedTemplates = []queried{builderModels, relationModels}
)

const (
	wordSeparators = " \t\n\r_-"
	snakeSeparator = "_"
)

func studly(name string) string {
	var b strings.Builder
	for word := range strings.FieldsFuncSeq(name, func(r rune) bool { return strings.ContainsRune(wordSeparators, r) }) {
		first, size := utf8.DecodeRuneInString(word)
		b.WriteRune(unicode.ToUpper(first))
		b.WriteString(word[size:])
	}
	return b.String()
}

func snake(name string) string {
	if strings.IndexFunc(name, func(r rune) bool { return r < 'a' || r > 'z' }) < 0 {
		return name
	}
	var words strings.Builder
	for word := range strings.FieldsSeq(name) {
		first, size := utf8.DecodeRuneInString(word)
		words.WriteRune(unicode.ToUpper(first))
		words.WriteString(word[size:])
	}
	var b strings.Builder
	for i, r := range []rune(words.String()) {
		if i > 0 && unicode.IsUpper(r) {
			b.WriteString(snakeSeparator)
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

package consumers

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/stubbedev/phpkit/symbols"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	classBroadcastsEvents       = `Illuminate\Database\Eloquent\BroadcastsEvents`
	classSoftDeletes            = `Illuminate\Database\Eloquent\SoftDeletes`
	classRoutesNotifications    = `Illuminate\Notifications\RoutesNotifications`
	classHasLocalePreference    = `Illuminate\Contracts\Translation\HasLocalePreference`
	classNotificationFacade     = `Illuminate\Support\Facades\Notification`
	classNotificationDispatcher = `Illuminate\Contracts\Notifications\Dispatcher`
	classMailFacade             = `Illuminate\Support\Facades\Mail`
	classMailer                 = `Illuminate\Contracts\Mail\Mailer`
	classPendingMail            = `Illuminate\Mail\PendingMail`
	classBroadcastFacade        = `Illuminate\Support\Facades\Broadcast`
	classBroadcaster            = `Illuminate\Broadcasting\Broadcasters\Broadcaster`
	classBroadcastManager       = `Illuminate\Broadcasting\BroadcastManager`
	classPendingBroadcast       = `Illuminate\Broadcasting\PendingBroadcast`

	prefixRouteNotification  = "routeNotificationFor"
	prefixChannel            = "to"
	methodReceivesBroadcasts = "receivesBroadcastNotificationsOn"
	methodPreferredLocale    = "preferredLocale"
	methodJoin               = "join"
)

type reach uint8

const (
	fromOutside reach = iota
	fromInside
)

type messageHook struct {
	base    string
	reach   reach
	members []string
}

type holder struct {
	class string
	edge  edge
}

type pendingHook struct {
	method string
	calls  []string
}

type modelBroadcast struct{ event, method string }

var (
	notifyCalls   = []string{"notify", "notifyNow"}
	sendCalls     = []string{"send", "sendNow"}
	toCalls       = []string{"to"}
	channelCalls  = []string{"channel"}
	toOthersCalls = []string{"toOthers"}
	viaCalls      = []string{"via"}

	messagingPassed = slices.Concat(sendCalls, toCalls, channelCalls, toOthersCalls, viaCalls)

	notificationSenders = []holder{{classNotificationFacade, classEdge}, {classNotificationDispatcher, objectEdge}}
	mailSenders         = []holder{{classMailFacade, classEdge}, {classMailer, objectEdge}, {classPendingMail, objectEdge}}
	broadcasters        = []holder{{classBroadcastFacade, classEdge}, {classBroadcaster, objectEdge}, {classBroadcastManager, objectEdge}}

	pendingHooks = []pendingHook{
		{method: "dontBroadcastToCurrentUser", calls: toOthersCalls},
		{method: "broadcastVia", calls: viaCalls},
	}

	createdHooks = []messageHook{
		{base: classMailable, reach: fromOutside, members: []string{"build", "backoff", "retryUntil", "failed"}},
		{base: classMailable, reach: fromInside, members: []string{
			"headers", "envelope", "content", "attachments", "middleware", "messageGroup", "deduplicationId",
		}},
		{base: classNotification, reach: fromOutside, members: []string{
			"via", "toMail", "toDatabase", "toArray", "toBroadcast", "databaseType", "initialDatabaseReadAtValue",
			"shouldSend", "afterSending", "viaConnections", "viaQueues", "withDelay", "messageGroup",
			"withMessageGroups", "deduplicationId", "withDeduplicators", "middleware", "failed", "backoff",
			"retryUntil", "broadcastOn", "broadcastWith", "broadcastType", "broadcastAs",
		}},
		{base: classShouldBroadcast, reach: fromOutside, members: []string{
			"broadcastOn", "broadcastAs", "broadcastWith", "broadcastWhen", "broadcastConnections",
			"broadcastQueue", "shouldBroadcastNow", "middleware", "failed",
		}},
	}

	modelBroadcasts = []modelBroadcast{
		{"created", "broadcastCreated"},
		{"updated", "broadcastUpdated"},
		{"deleted", "broadcastDeleted"},
		{"trashed", "broadcastTrashed"},
		{"restored", "broadcastRestored"},
	}
	softDeleteEvents = []string{"trashed", "restored"}

	modelBroadcastHooks = []messageHook{
		{base: classBroadcastsEvents, reach: fromOutside, members: []string{"broadcastOn", "broadcastAs", "broadcastWith"}},
		{base: classBroadcastsEvents, reach: fromInside, members: []string{
			"broadcastConnection", "broadcastQueue", "broadcastAfterCommit", "newBroadcastableEvent",
		}},
	}
)

func (f *framework) callableBy(class, method string, r reach) bool {
	found, ok := realMethod(f.h, class, method)
	if !ok {
		return false
	}
	if r == fromOutside {
		return found.Visibility() == symbols.Public
	}
	return found.Visibility() != symbols.Private
}

func (f *framework) hookedBy(hooks []messageHook, class, method string) bool {
	return slices.ContainsFunc(hooks, func(h messageHook) bool {
		return listed(h.members, method) && f.basedOn(class, h.base) && f.callableBy(class, method, h.reach)
	})
}

func customChannel(method string) bool {
	rest, ok := strings.CutPrefix(method, prefixChannel)
	first, size := utf8.DecodeRuneInString(rest)
	return ok && size > 0 && unicode.IsUpper(first)
}

func (f *framework) messages(class, method string) []trigger {
	found := f.createdMessageHooks(class, method)
	found = append(found, f.modelBroadcastTriggers(class, method)...)
	found = append(found, f.notifiables(class, method)...)
	found = append(found, f.channelJoins(class, method)...)
	return append(found, f.pendingBroadcasts(class, method)...)
}

func createdMessage(class, method string, r target.Resolution) []trigger {
	return []trigger{{occasions: []occasion{runs{class: class, method: method}}, resolution: r}}
}

func (f *framework) createdMessageHooks(class, method string) []trigger {
	uniqueBroadcast := f.basedOn(class, classShouldBroadcast) && f.hooked([]hooked{uniqueLock}, class, method) && f.callableBy(class, method, fromOutside)
	if uniqueBroadcast || f.hookedBy(createdHooks, class, method) {
		return createdMessage(class, method, target.Typed)
	}
	if f.basedOn(class, classNotification) && customChannel(method) && f.callableBy(class, method, fromOutside) {
		return createdMessage(class, method, target.ByName)
	}
	return nil
}

func (f *framework) modelBroadcastTriggers(class, method string) []trigger {
	if !f.basedOn(class, index.EloquentModel) || !f.basedOn(class, classBroadcastsEvents) {
		return nil
	}
	soft := f.basedOn(class, classSoftDeletes)
	hooked := f.hookedBy(modelBroadcastHooks, class, method)
	callable := f.callableBy(class, method, fromInside)
	var events []string
	for _, b := range modelBroadcasts {
		if !soft && slices.Contains(softDeleteEvents, b.event) {
			continue
		}
		if hooked || callable && strings.EqualFold(b.method, method) {
			events = append(events, b.event)
		}
	}
	occasions := modelCallsOn(class, events)
	if len(occasions) == 0 {
		return nil
	}
	return []trigger{{cause: modelHookCause{model: class}, occasions: occasions, resolution: target.Typed}}
}

func passedBy(holders []holder, members []string, at passedSlot, class string) []occasion {
	occasions := make([]occasion, 0, len(holders))
	for _, h := range holders {
		occasions = append(occasions, passing{class: h.class, edge: h.edge, members: members, at: at, passed: class})
	}
	return occasions
}

func (f *framework) notifiables(class, method string) []trigger {
	notifiable := f.basedOn(class, classRoutesNotifications)
	routes := notifiable && len(method) > len(prefixRouteNotification) && strings.EqualFold(method[:len(prefixRouteNotification)], prefixRouteNotification) &&
		f.callableBy(class, method, fromInside)
	receives := notifiable && strings.EqualFold(method, methodReceivesBroadcasts) && f.callableBy(class, method, fromOutside)
	locale := strings.EqualFold(method, methodPreferredLocale) && f.basedOn(class, classHasLocalePreference) && f.callableBy(class, method, fromOutside)
	if !routes && !receives && !locale {
		return nil
	}
	var occasions []occasion
	if notifiable {
		occasions = append(occasions, call{side: instanceSide, class: class, members: notifyCalls})
		occasions = append(occasions, passedBy(notificationSenders, sendCalls, argumentSlot{position: 0, items: itemEach}, class)...)
	}
	if locale {
		occasions = append(occasions, passedBy(mailSenders, toCalls, argumentSlot{position: 0, items: itemValue}, class)...)
	}
	return []trigger{{occasions: occasions, resolution: target.Typed}}
}

func (f *framework) channelJoins(class, method string) []trigger {
	if !strings.EqualFold(method, methodJoin) || !f.callableBy(class, method, fromOutside) {
		return nil
	}
	return []trigger{{occasions: passedBy(broadcasters, channelCalls, argumentSlot{position: 1, items: itemValue}, class), resolution: target.Typed}}
}

func (f *framework) pendingBroadcasts(class, method string) []trigger {
	var found []trigger
	for _, p := range pendingHooks {
		if strings.EqualFold(p.method, method) && f.callableBy(class, method, fromOutside) {
			found = append(found, trigger{
				occasions:  passedBy([]holder{{classPendingBroadcast, objectEdge}}, p.calls, originSlot{}, class),
				resolution: target.Typed,
			})
		}
	}
	return found
}

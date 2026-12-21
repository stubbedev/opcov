package consumers

import (
	"slices"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/scripts"
)

const (
	classLogManager    = `Illuminate\Log\LogManager`
	methodConnection   = "connection"
	methodDriver       = "driver"
	methodOnConnection = "onConnection"
	methodDispatchJob  = "dispatch"
	propertyConnection = methodConnection
)

type instances interface{ instances() }

type configuredInstances struct {
	collection string
	driver     string
	fallback   string
	alsoByName bool
}

type driverInstances struct{ fallback string }

type clientInstances struct{ key, assumed string }

type declaredInstances struct{}

func (configuredInstances) instances() {}
func (driverInstances) instances()     {}
func (clientInstances) instances()     {}
func (declaredInstances) instances()   {}

type fixedInstance struct{ member, key, assumed string }

type managerFamily struct {
	manager      string
	selectors    []string
	forwarded    []string
	instances    instances
	fixed        []fixedInstance
	connectsJobs bool
}

var (
	authInstances = configuredInstances{collection: "auth.guards", driver: optionDriver, fallback: "auth.defaults.guard"}

	authFamily = managerFamily{manager: classAuthManager, selectors: []string{"guard"}, instances: authInstances}

	logFamily = managerFamily{
		manager: classLogManager, selectors: []string{"channel", methodDriver},
		forwarded: []string{"emergency", "alert", "critical", "error", "warning", "notice", "info", "debug", "log"},
		instances: configuredInstances{collection: scripts.LogChannels, driver: optionDriver, fallback: "logging.default"},
	}

	managerFamilies = []*managerFamily{
		&authFamily,
		&logFamily,
		{
			manager: `Illuminate\Filesystem\FilesystemManager`, selectors: []string{"disk", "drive"},
			instances: configuredInstances{collection: "filesystems.disks", driver: optionDriver, fallback: "filesystems.default"},
			fixed:     []fixedInstance{{member: "cloud", key: "filesystems.cloud", assumed: "s3"}},
		},
		{
			manager: `Illuminate\Cache\CacheManager`, selectors: []string{"store", methodDriver},
			instances: configuredInstances{collection: "cache.stores", driver: optionDriver, fallback: "cache.default"},
		},
		{
			manager: `Illuminate\Mail\MailManager`, selectors: []string{"mailer", methodDriver},
			instances: configuredInstances{collection: "mail.mailers", driver: "transport", fallback: "mail.default"},
		},
		{
			manager: `Illuminate\Queue\QueueManager`, selectors: []string{methodConnection},
			instances:    configuredInstances{collection: "queue.connections", driver: optionDriver, fallback: "queue.default"},
			connectsJobs: true,
		},
		{
			manager: `Illuminate\Database\DatabaseManager`, selectors: []string{methodConnection},
			instances: configuredInstances{collection: "database.connections", driver: optionDriver, fallback: "database.default", alsoByName: true},
		},
		{
			manager: `Illuminate\Redis\RedisManager`, selectors: []string{methodConnection, "resolve"},
			instances: clientInstances{key: "database.redis.client", assumed: "phpredis"},
		},
		{
			manager: `Illuminate\Support\MultipleInstanceManager`, selectors: []string{"instance", methodDriver},
			instances: declaredInstances{},
		},
		{
			manager: `Illuminate\Broadcasting\BroadcastManager`, selectors: []string{methodConnection, methodDriver},
			instances: configuredInstances{collection: "broadcasting.connections", driver: optionDriver, fallback: "broadcasting.default"},
		},
		{
			manager: `Illuminate\Session\SessionManager`, selectors: []string{methodDriver},
			instances: driverInstances{fallback: "session.driver"},
		},
		{
			manager: `Illuminate\Hashing\HashManager`, selectors: []string{methodDriver},
			instances: driverInstances{fallback: "hashing.driver"},
		},
		{manager: `Illuminate\Support\Manager`, selectors: []string{methodDriver}, instances: driverInstances{}},
	}

	reroutingMembers = []string{methodOnConnection}

	selectorMembers = func() []string {
		members := slices.Clone(reroutingMembers)
		for _, f := range managerFamilies {
			members = append(members, f.selectors...)
		}
		return sortedSet(members)
	}()
)

func familyOf(h *index.Hierarchy, manager string) (*managerFamily, bool) {
	i := slices.IndexFunc(managerFamilies, func(f *managerFamily) bool {
		return h.Exists(manager) && h.Exists(f.manager) && h.Is(manager, f.manager)
	})
	if i < 0 {
		return nil, false
	}
	return managerFamilies[i], true
}

func (f *managerFamily) needles() []string {
	needles := slices.Concat(f.selectors, f.forwarded)
	for _, fixed := range f.fixed {
		needles = append(needles, fixed.member)
	}
	if f.connectsJobs {
		needles = append(needles, methodOnConnection, methodDispatchJob, newWord)
	}
	return needles
}

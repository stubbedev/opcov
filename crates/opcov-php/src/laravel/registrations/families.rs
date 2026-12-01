use crate::hierarchy::Hierarchy;

const SUPPORT_MANAGER: &str = "Illuminate\\Support\\Manager";
const DISPATCH: &str = "dispatch";

fn listed(list: &[&str], member: &str) -> bool {
    return list
        .iter()
        .any(|name| return name.eq_ignore_ascii_case(member));
}
const LOGGED: &[&str] = &[
    "emergency",
    "alert",
    "critical",
    "error",
    "warning",
    "notice",
    "info",
    "debug",
    "log",
];

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Keyed {
    Driver,
    NameOrDriver,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Instances {
    Configured {
        collection: &'static str,
        driver: &'static str,
        default: &'static str,
        keyed: Keyed,
    },
    Drivers {
        default: Option<&'static str>,
    },
    Client {
        key: &'static str,
        fallback: &'static str,
    },
    Declared,
}

#[derive(Debug, PartialEq, Eq)]
pub(crate) struct Fixed {
    pub(crate) member: &'static str,
    pub(crate) key: &'static str,
    pub(crate) fallback: &'static str,
}

#[derive(Debug, PartialEq, Eq)]
pub(crate) struct Jobs {
    pub(crate) queued: &'static str,
    pub(crate) property: &'static str,
    pub(crate) choosers: &'static [&'static str],
    pub(crate) chained: &'static [&'static str],
}

#[derive(Debug, PartialEq, Eq)]
pub(crate) struct Family {
    pub(crate) manager: &'static str,
    pub(crate) selectors: &'static [&'static str],
    pub(crate) forwarded: &'static [&'static str],
    pub(crate) instances: Instances,
    pub(crate) fixed: &'static [Fixed],
    pub(crate) jobs: Option<&'static Jobs>,
}

const fn configured(
    manager: &'static str,
    selectors: &'static [&'static str],
    collection: &'static str,
    driver: &'static str,
    default: &'static str,
) -> Family {
    return Family {
        manager,
        selectors,
        forwarded: &[],
        instances: Instances::Configured {
            collection,
            driver,
            default,
            keyed: Keyed::Driver,
        },
        fixed: &[],
        jobs: None,
    };
}

pub(crate) static AUTH: Family = configured(
    "Illuminate\\Auth\\AuthManager",
    &["guard"],
    "auth.guards",
    "driver",
    "auth.defaults.guard",
);

pub(crate) static LOG: Family = Family {
    manager: "Illuminate\\Log\\LogManager",
    selectors: &["channel", "driver"],
    forwarded: LOGGED,
    instances: Instances::Configured {
        collection: "logging.channels",
        driver: "driver",
        default: "logging.default",
        keyed: Keyed::Driver,
    },
    fixed: &[],
    jobs: None,
};

static QUEUED: Jobs = Jobs {
    queued: "Illuminate\\Contracts\\Queue\\ShouldQueue",
    property: "$connection",
    choosers: &["onConnection"],
    chained: &[
        "Illuminate\\Foundation\\Bus\\PendingDispatch",
        "Illuminate\\Bus\\Queueable",
    ],
};

static FAMILIES: [&Family; 13] = [
    &AUTH,
    &LOG,
    &Family {
        fixed: &[Fixed {
            member: "cloud",
            key: "filesystems.cloud",
            fallback: "s3",
        }],
        ..configured(
            "Illuminate\\Filesystem\\FilesystemManager",
            &["disk", "drive"],
            "filesystems.disks",
            "driver",
            "filesystems.default",
        )
    },
    &configured(
        "Illuminate\\Cache\\CacheManager",
        &["store", "driver"],
        "cache.stores",
        "driver",
        "cache.default",
    ),
    &configured(
        "Illuminate\\Mail\\MailManager",
        &["mailer", "driver"],
        "mail.mailers",
        "transport",
        "mail.default",
    ),
    &Family {
        jobs: Some(&QUEUED),
        ..configured(
            "Illuminate\\Queue\\QueueManager",
            &["connection"],
            "queue.connections",
            "driver",
            "queue.default",
        )
    },
    &Family {
        manager: "Illuminate\\Database\\DatabaseManager",
        selectors: &["connection"],
        forwarded: &[],
        instances: Instances::Configured {
            collection: "database.connections",
            driver: "driver",
            default: "database.default",
            keyed: Keyed::NameOrDriver,
        },
        fixed: &[],
        jobs: None,
    },
    &Family {
        manager: "Illuminate\\Redis\\RedisManager",
        selectors: &["connection", "resolve"],
        forwarded: &[],
        instances: Instances::Client {
            key: "database.redis.client",
            fallback: "phpredis",
        },
        fixed: &[],
        jobs: None,
    },
    &Family {
        manager: "Illuminate\\Support\\MultipleInstanceManager",
        selectors: &["instance", "driver"],
        forwarded: &[],
        instances: Instances::Declared,
        fixed: &[],
        jobs: None,
    },
    &configured(
        "Illuminate\\Broadcasting\\BroadcastManager",
        &["connection", "driver"],
        "broadcasting.connections",
        "driver",
        "broadcasting.default",
    ),
    &Family {
        manager: "Illuminate\\Session\\SessionManager",
        selectors: &["driver"],
        forwarded: &[],
        instances: Instances::Drivers {
            default: Some("session.driver"),
        },
        fixed: &[],
        jobs: None,
    },
    &Family {
        manager: "Illuminate\\Hashing\\HashManager",
        selectors: &["driver"],
        forwarded: &[],
        instances: Instances::Drivers {
            default: Some("hashing.driver"),
        },
        fixed: &[],
        jobs: None,
    },
    &Family {
        manager: SUPPORT_MANAGER,
        selectors: &["driver"],
        forwarded: &[],
        instances: Instances::Drivers { default: None },
        fixed: &[],
        jobs: None,
    },
];

impl Family {
    pub(crate) fn of(hierarchy: Hierarchy<'_>, class: &str) -> Option<&'static Self> {
        if !hierarchy.exists(class) {
            return None;
        }
        return FAMILIES.iter().copied().find(|family| {
            return hierarchy.exists(family.manager) && hierarchy.is(class, family.manager);
        });
    }

    pub(crate) fn selector(member: &str) -> bool {
        return FAMILIES.iter().any(|family| {
            return family.selects(member)
                || family.fixed(member).is_some()
                || family
                    .jobs
                    .is_some_and(|jobs| return listed(jobs.choosers, member));
        });
    }

    pub(crate) fn fixed(&self, member: &str) -> Option<&'static Fixed> {
        return self
            .fixed
            .iter()
            .find(|fixed| return fixed.member.eq_ignore_ascii_case(member));
    }

    pub(crate) fn selects(&self, member: &str) -> bool {
        return listed(self.selectors, member);
    }

    pub(crate) fn forwards(&self, member: &str) -> bool {
        return listed(self.forwarded, member);
    }

    pub(crate) fn needles(&self) -> impl Iterator<Item = &'static str> {
        return self
            .selectors
            .iter()
            .chain(self.forwarded)
            .copied()
            .chain(self.fixed.iter().map(|fixed| return fixed.member))
            .chain(
                self.jobs
                    .into_iter()
                    .flat_map(|jobs| return jobs.choosers.iter().copied()),
            )
            .chain(self.jobs.map(|_| return DISPATCH));
    }
}

use crate::hierarchy::Hierarchy;

const SUPPORT_MANAGER: &str = "Illuminate\\Support\\Manager";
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
pub(crate) enum Instances {
    Configured {
        collection: &'static str,
        driver: &'static str,
        default: &'static str,
    },
    Drivers {
        default: Option<&'static str>,
    },
}

#[derive(Debug, PartialEq, Eq)]
pub(crate) struct Family {
    pub(crate) manager: &'static str,
    pub(crate) selectors: &'static [&'static str],
    pub(crate) forwarded: &'static [&'static str],
    pub(crate) instances: Instances,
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
        },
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
    },
};

static FAMILIES: [&Family; 10] = [
    &AUTH,
    &LOG,
    &configured(
        "Illuminate\\Filesystem\\FilesystemManager",
        &["disk", "drive"],
        "filesystems.disks",
        "driver",
        "filesystems.default",
    ),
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
    &configured(
        "Illuminate\\Queue\\QueueManager",
        &["connection"],
        "queue.connections",
        "driver",
        "queue.default",
    ),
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
    },
    &Family {
        manager: "Illuminate\\Hashing\\HashManager",
        selectors: &["driver"],
        forwarded: &[],
        instances: Instances::Drivers {
            default: Some("hashing.driver"),
        },
    },
    &Family {
        manager: SUPPORT_MANAGER,
        selectors: &["driver"],
        forwarded: &[],
        instances: Instances::Drivers { default: None },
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
        return FAMILIES.iter().any(|family| return family.selects(member));
    }

    pub(crate) fn selects(&self, member: &str) -> bool {
        return self
            .selectors
            .iter()
            .any(|selector| return selector.eq_ignore_ascii_case(member));
    }

    pub(crate) fn forwards(&self, member: &str) -> bool {
        return self
            .forwarded
            .iter()
            .any(|forwarded| return forwarded.eq_ignore_ascii_case(member));
    }

    pub(crate) fn needles(&self) -> impl Iterator<Item = &'static str> {
        return self.selectors.iter().chain(self.forwarded).copied();
    }
}

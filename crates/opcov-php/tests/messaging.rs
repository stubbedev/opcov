#[cfg(test)]
mod messaging {
    use std::path::{Path, PathBuf};
    use std::sync::OnceLock;

    use opcov_php::{Index, Project, Request};

    fn root() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/messaging");
    }

    fn index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX.get_or_init(|| {
            return Index::build(&Project::open(&root()).unwrap()).unwrap();
        });
    }

    fn uses_within(within: &[&str], targets: &[&str]) -> Vec<String> {
        let request = Request {
            targets: targets
                .iter()
                .map(|target| return target.parse().unwrap())
                .collect(),
            within: within
                .iter()
                .map(|path| return (*path).to_owned())
                .collect(),
        };
        return index()
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| {
                return format!(
                    "{}:{} {} {:?}",
                    found.path, found.line, found.target, found.resolution
                );
            })
            .collect();
    }

    fn uses(targets: &[&str]) -> Vec<String> {
        return uses_within(&["app/Uses"], targets);
    }

    #[test]
    fn creating_a_mailable_reaches_the_hooks_laravel_calls_while_sending_it() {
        let found = uses(&[
            "method App\\Mail\\OrderShipped::build",
            "method App\\Mail\\OrderShipped::envelope",
            "method App\\Mail\\OrderShipped::content",
            "method App\\Mail\\OrderShipped::attachments",
            "method App\\Mail\\OrderShipped::failed",
            "method App\\Mail\\OrderShipped::backoff",
            "method App\\Mail\\OrderShipped::summary",
            "method App\\Mail\\Lookalike::build",
        ]);
        assert_eq!(
            found,
            [
                "app/Uses/Sends.php:24 method App\\Mail\\OrderShipped::backoff Typed",
                "app/Uses/Sends.php:24 method App\\Mail\\OrderShipped::build Typed",
                "app/Uses/Sends.php:24 method App\\Mail\\OrderShipped::content Typed",
                "app/Uses/Sends.php:24 method App\\Mail\\OrderShipped::envelope Typed",
            ],
            "Mailable::prepareMailableForDelivery calls build through the container and envelope and content on $this, SendQueuedMailable calls backoff from outside; a private attachments, a protected failed, an ordinary method and a class that is not a mailable are not reached"
        );
    }

    #[test]
    fn creating_a_notification_reaches_via_and_each_channel_hook() {
        let found = uses(&[
            "method App\\Notifications\\InvoicePaid::via",
            "method App\\Notifications\\InvoicePaid::toMail",
            "method App\\Notifications\\InvoicePaid::toArray",
            "method App\\Notifications\\InvoicePaid::toSlack",
            "method App\\Notifications\\InvoicePaid::shouldSend",
            "method App\\Notifications\\InvoicePaid::toInternal",
            "method App\\Notifications\\InvoicePaid::total",
            "method App\\Notifications\\InvoicePaid::topic",
        ]);
        let mut expected = Vec::new();
        for line in [25, 26, 27, 28] {
            for (hook, resolution) in [
                ("shouldSend", "Typed"),
                ("toArray", "Typed"),
                ("toMail", "Typed"),
                ("toSlack", "ByName"),
                ("via", "Typed"),
            ] {
                expected.push(format!(
                    "app/Uses/Sends.php:{line} method App\\Notifications\\InvoicePaid::{hook} {resolution}"
                ));
            }
        }
        assert_eq!(
            found, expected,
            "NotificationSender calls via and shouldSend, MailChannel toMail and DatabaseChannel toArray; a to{{Channel}} method is called by a channel opcov cannot name, so by name; a protected channel method, an ordinary method and topic are not hooks"
        );
    }

    #[test]
    fn notifying_reaches_the_notifiables_routing_hooks() {
        let found = uses(&[
            "method App\\Models\\User::routeNotificationForSlack",
            "method App\\Models\\User::routeNotificationForMail",
            "method App\\Models\\User::preferredLocale",
            "method App\\Models\\User::receivesBroadcastNotificationsOn",
            "method App\\Models\\Customer::preferredLocale",
        ]);
        let mut expected = vec![
            "app/Uses/Sends.php:24 method App\\Models\\User::preferredLocale Typed".to_owned(),
        ];
        for (line, resolution) in [(25, "Typed"), (26, "Typed"), (28, "Unresolved(Receiver)")] {
            for hook in [
                "preferredLocale",
                "receivesBroadcastNotificationsOn",
                "routeNotificationForMail",
                "routeNotificationForSlack",
            ] {
                expected.push(format!(
                    "app/Uses/Sends.php:{line} method App\\Models\\User::{hook} {resolution}"
                ));
            }
        }
        expected.push(
            "app/Uses/Sends.php:31 method App\\Models\\Customer::preferredLocale Typed".to_owned(),
        );
        assert_eq!(
            found, expected,
            "notify and Notification::send over a collection of users route through RoutesNotifications and the HasLocalePreference check, an untyped notifiable unresolved, and PendingMail::to asks a recipient for its locale; an array of customers that cannot be notified does not route"
        );
    }

    #[test]
    fn dispatching_a_broadcast_event_reaches_its_broadcast_hooks() {
        let found = uses(&[
            "method App\\Events\\OrderUpdated::broadcastOn",
            "method App\\Events\\OrderUpdated::broadcastAs",
            "method App\\Events\\OrderUpdated::broadcastWith",
            "method App\\Events\\OrderUpdated::broadcastWhen",
            "method App\\Events\\OrderUpdated::uniqueId",
            "method App\\Events\\StockReserved::broadcastOn",
            "method App\\Events\\StockReserved::uniqueId",
        ]);
        assert_eq!(
            found,
            [
                "app/Uses/Sends.php:29 method App\\Events\\OrderUpdated::broadcastAs Typed",
                "app/Uses/Sends.php:29 method App\\Events\\OrderUpdated::broadcastOn Typed",
                "app/Uses/Sends.php:29 method App\\Events\\OrderUpdated::broadcastWhen Typed",
                "app/Uses/Sends.php:29 method App\\Events\\OrderUpdated::broadcastWith Typed",
                "app/Uses/Sends.php:30 method App\\Events\\StockReserved::broadcastOn Typed",
                "app/Uses/Sends.php:30 method App\\Events\\StockReserved::uniqueId Typed",
            ],
            "Dispatcher::shouldBroadcast asks broadcastWhen, BroadcastEvent calls broadcastOn, broadcastAs and broadcastWith, UniqueBroadcastEvent asks a ShouldBeUnique event for uniqueId; an event that is not unique does not"
        );
    }

    #[test]
    fn saving_a_model_that_broadcasts_its_events_reaches_its_broadcast_hooks() {
        let found = uses(&[
            "method App\\Models\\Order::broadcastOn",
            "method App\\Models\\Order::broadcastWith",
            "method App\\Models\\Track::broadcastAs",
            "method App\\Models\\Track::broadcastTrashed",
        ]);
        assert_eq!(
            found,
            [
                "app/Uses/Sends.php:32 method App\\Models\\Order::broadcastOn Typed",
                "app/Uses/Sends.php:32 method App\\Models\\Order::broadcastWith Typed",
                "app/Uses/Sends.php:33 method App\\Models\\Track::broadcastAs Typed",
                "app/Uses/Sends.php:33 method App\\Models\\Track::broadcastTrashed Typed",
                "app/Uses/Sends.php:34 method App\\Models\\Track::broadcastAs Typed",
            ],
            "BroadcastsEvents boots created, updated and deleted listeners, and trashed and restored ones only on a soft-deleting model"
        );
    }

    #[test]
    fn a_pending_broadcast_calls_the_hooks_of_the_event_it_was_created_for() {
        let found = uses(&[
            "method App\\Events\\ShipmentMoved::dontBroadcastToCurrentUser",
            "method App\\Events\\ShipmentMoved::broadcastVia",
            "method App\\Events\\SeatTaken::dontBroadcastToCurrentUser",
        ])
        .into_iter()
        .filter(|found| return found.starts_with("app/Uses/Pending.php:"))
        .collect::<Vec<String>>();
        assert_eq!(
            found,
            [
                "app/Uses/Pending.php:12 method App\\Events\\ShipmentMoved::dontBroadcastToCurrentUser Typed",
                "app/Uses/Pending.php:13 method App\\Events\\ShipmentMoved::broadcastVia Typed",
                "app/Uses/Pending.php:14 method App\\Events\\ShipmentMoved::dontBroadcastToCurrentUser Typed",
                "app/Uses/Pending.php:15 method App\\Events\\SeatTaken::dontBroadcastToCurrentUser Unresolved(Receiver)",
                "app/Uses/Pending.php:15 method App\\Events\\ShipmentMoved::dontBroadcastToCurrentUser Unresolved(Receiver)",
            ],
            "PendingBroadcast::toOthers and via call the event broadcast() or Dispatchable::broadcast() was given; a pending broadcast kept in a variable holds an event opcov cannot name, and an unknown object's toOthers is no pending broadcast"
        );
    }

    #[test]
    fn an_unknown_receiver_with_unknown_arguments_does_not_send() {
        let found = uses(&[
            "method App\\Models\\User::routeNotificationForMail",
            "method App\\Models\\User::preferredLocale",
            "method App\\Models\\Customer::preferredLocale",
        ])
        .into_iter()
        .filter(|found| return found.starts_with("app/Uses/Pending.php:"))
        .collect::<Vec<String>>();
        assert_eq!(
            found,
            Vec::<String>::new(),
            "send and to on an unknown object with unknown arguments are no notification or mail, unlike Notification::send with an unknown notifiable"
        );
    }

    #[test]
    fn an_instance_call_on_the_mail_facade_is_no_mailable() {
        assert_eq!(
            uses(&["method App\\Models\\Subscriber::preferredLocale"]),
            [
                "app/Uses/Calls.php:13 method App\\Models\\Subscriber::preferredLocale Typed",
                "app/Uses/Calls.php:14 method App\\Models\\Subscriber::preferredLocale Typed",
                "app/Uses/Calls.php:15 method App\\Models\\Subscriber::preferredLocale Unresolved(Receiver)",
                "app/Uses/Calls.php:16 method App\\Models\\Subscriber::preferredLocale Unresolved(Receiver)",
            ],
            "Mail::to is the facade's class-side entry, so an instance call on a Mail facade is no mail and neither is a class-side call on an unknown class; the Mailer contract and an unknown object still reach the notifiable's locale"
        );
    }

    #[test]
    fn a_class_side_to_and_a_mailer_to_still_reach_the_notifiable() {
        let found = uses(&["method App\\Models\\Subscriber::preferredLocale"]);
        assert_eq!(
            found
                .iter()
                .filter(|found| {
                    return found.starts_with("app/Uses/Calls.php:13")
                        || found.starts_with("app/Uses/Calls.php:14");
                })
                .cloned()
                .collect::<Vec<String>>(),
            [
                "app/Uses/Calls.php:13 method App\\Models\\Subscriber::preferredLocale Typed",
                "app/Uses/Calls.php:14 method App\\Models\\Subscriber::preferredLocale Typed",
            ],
            "a known receiver on either side of the facade still resolves: Mail::to class-side and the Mailer contract object-side"
        );
    }

    #[test]
    fn registering_a_channel_class_reaches_its_join_method() {
        let found = uses_within(
            &["app/Uses", "routes"],
            &[
                "method App\\Broadcasting\\OrderChannel::join",
                "method App\\Broadcasting\\UnusedChannel::join",
            ],
        );
        assert_eq!(
            found,
            [
                "app/Uses/Channels.php:12 method App\\Broadcasting\\OrderChannel::join Typed",
                "routes/channels.php:6 method App\\Broadcasting\\OrderChannel::join Typed",
            ],
            "Broadcaster::normalizeChannelHandlerToCallable makes the class and calls join; a channel class nothing registers is not reached"
        );
    }
}

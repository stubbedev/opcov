#[cfg(test)]
#[path = "support/fixture.rs"]
mod fixture;

#[cfg(test)]
mod listener_edges {
    use opcov_php::{Index, Project, Request, Resolution};

    use crate::fixture::project_copy;

    const EVENTS: (&str, &str) = (
        "app/Shop/Events.php",
        "<?php

namespace App\\Shop;

class OrderPlaced
{
}

class OrderShipped
{
}

class OrderPaid
{
}

class OrderRefunded
{
}
",
    );

    const CREATES: (&str, &str) = (
        "app/Shop/Creates.php",
        "<?php

namespace App\\Shop;

final class Creates
{
    public function placed(): void { new OrderPlaced(); }
    public function shipped(): void { new OrderShipped(); }
    public function paid(): void { new OrderPaid(); }
    public function refunded(): void { new OrderRefunded(); }
}
",
    );

    const LISTENERS: (&str, &str) = (
        "app/Shop/Listeners.php",
        "<?php

namespace App\\Shop;

use Illuminate\\Contracts\\Events\\Dispatcher;

final class PlacedListener
{
    public function handle(OrderPlaced $event): void {}
}

final class ShippedListener
{
    public function handle(OrderShipped $event): void {}
}

final class RefundedListener
{
    public function handle(OrderRefunded $event): void {}
}

final class LateListener
{
    public function handle(OrderPaid $event): void {}
}

final class CachedListener
{
    public function handle(OrderPlaced $event): void {}
}

final class PaidSubscriber
{
    public function onPaid(OrderPaid $event): void {}

    public function subscribe(Dispatcher $events): array
    {
        return [OrderPaid::class => 'onPaid'];
    }
}
",
    );

    const PROVIDERS: (&str, &str) = (
        "bootstrap/providers.php",
        "<?php

return [
    App\\Providers\\AppServiceProvider::class,
    App\\Shop\\ShopEvents::class,
];
",
    );

    const SHOP_EVENTS: (&str, &str) = (
        "app/Shop/ShopEvents.php",
        "<?php

namespace App\\Shop;

use Illuminate\\Foundation\\Support\\Providers\\EventServiceProvider;

final class ShopEvents extends EventServiceProvider
{
    protected $listen = [OrderPlaced::class => [PlacedListener::class]];

    protected $subscribe = [];

    public function register(): void
    {
        parent::register();
        $this->listen[OrderShipped::class] = [ShippedListener::class];
        $this->subscribe[] = PaidSubscriber::class;
        $this->refunds();
    }

    public function boot(): void
    {
        $this->listen[OrderPaid::class] = [LateListener::class];
    }

    private function refunds(): void
    {
        $this->listen[OrderRefunded::class][] = RefundedListener::class;
    }
}
",
    );

    fn index(name: &str, files: &[(&str, &str)]) -> Index {
        let root = project_copy(name);
        for (path, source) in
            files
                .iter()
                .chain([&EVENTS, &CREATES, &LISTENERS, &PROVIDERS, &SHOP_EVENTS])
        {
            let path = root.join(path);
            std::fs::create_dir_all(path.parent().unwrap()).unwrap();
            std::fs::write(path, source).unwrap();
        }
        return Index::build(&Project::open(&root).unwrap()).unwrap();
    }

    fn uses(index: &Index, targets: &[&str]) -> Vec<(String, Resolution)> {
        let request = Request {
            targets: targets
                .iter()
                .map(|target| return format!("method {target}").parse().unwrap())
                .collect(),
            within: vec!["app/Shop".to_owned()],
        };
        return index
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| {
                return (
                    format!("{}:{} {}", found.path, found.line, found.target),
                    found.resolution,
                );
            })
            .collect();
    }

    fn typed(text: &str) -> (String, Resolution) {
        return (text.to_owned(), Resolution::Typed);
    }

    fn by_name(text: &str) -> (String, Resolution) {
        return (text.to_owned(), Resolution::ByName);
    }

    const TARGETS: [&str; 6] = [
        "App\\Shop\\PlacedListener::handle",
        "App\\Shop\\ShippedListener::handle",
        "App\\Shop\\RefundedListener::handle",
        "App\\Shop\\LateListener::handle",
        "App\\Shop\\CachedListener::handle",
        "App\\Shop\\PaidSubscriber::onPaid",
    ];

    #[test]
    fn listen_and_subscribe_written_before_booting_register_and_later_writes_do_not() {
        let index = index("listener-edges-runtime", &[]);
        assert_eq!(
            uses(&index, &TARGETS),
            vec![
                typed("app/Shop/Creates.php:7 method App\\Shop\\PlacedListener::handle"),
                typed("app/Shop/Creates.php:8 method App\\Shop\\ShippedListener::handle"),
                typed("app/Shop/Creates.php:9 method App\\Shop\\PaidSubscriber::onPaid"),
                typed("app/Shop/Creates.php:10 method App\\Shop\\RefundedListener::handle"),
            ],
            "the property default, register() and a helper it calls fill $listen and $subscribe before the booting \
             callback reads them; boot() runs after it, so its write registers nothing"
        );
    }

    #[test]
    fn the_cached_event_map_replaces_discovery_and_the_listen_property() {
        let index = index(
            "listener-edges-cached",
            &[(
                "bootstrap/cache/events.php",
                "<?php return array (
  'App\\\\Shop\\\\ShopEvents' => 
  array (
    'App\\\\Shop\\\\OrderPlaced' => 
    array (
      0 => 'App\\\\Shop\\\\CachedListener@handle',
    ),
  ),
);
",
            )],
        );
        assert_eq!(
            uses(&index, &TARGETS),
            vec![
                typed("app/Shop/Creates.php:7 method App\\Shop\\CachedListener::handle"),
                typed("app/Shop/Creates.php:9 method App\\Shop\\PaidSubscriber::onPaid"),
            ],
            "with bootstrap/cache/events.php present getEvents() returns the provider's cached entry instead of \
             listens() and discovery, while $subscribe still registers"
        );
    }

    #[test]
    fn a_custom_class_name_guess_makes_discovered_listeners_by_name() {
        let index = index(
            "listener-edges-guess",
            &[
                (
                    "vendor/laravel/framework/src/Illuminate/Foundation/Events/DiscoverEvents.php",
                    "<?php

namespace Illuminate\\Foundation\\Events;

class DiscoverEvents
{
    public static $guessClassNamesUsingCallback;

    public static function guessClassNamesUsing(callable $callback)
    {
        static::$guessClassNamesUsingCallback = $callback;
    }
}
",
                ),
                (
                    "app/Providers/AppServiceProvider.php",
                    "<?php

namespace App\\Providers;

use Illuminate\\Foundation\\Events\\DiscoverEvents;
use Illuminate\\Support\\ServiceProvider;

class AppServiceProvider extends ServiceProvider
{
    public function register(): void
    {
        DiscoverEvents::guessClassNamesUsing(fn ($file, $basePath) => 'App\\\\Listeners\\\\'.$file->getBasename('.php'));
    }
}
",
                ),
                (
                    "app/Listeners/DefaultListener.php",
                    "<?php

namespace App\\Listeners;

use App\\Shop\\OrderShipped;

final class DefaultListener
{
    public function handle(OrderShipped $event): void {}
}
",
                ),
            ],
        );
        assert_eq!(
            uses(&index, &["App\\Listeners\\DefaultListener::handle"]),
            vec![by_name(
                "app/Shop/Creates.php:8 method App\\Listeners\\DefaultListener::handle"
            )],
            "a guessClassNamesUsing() callback decides at runtime which class each discovered file names"
        );
    }
}

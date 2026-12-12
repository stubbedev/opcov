#[cfg(test)]
#[path = "support/fixture.rs"]
mod fixture;

#[cfg(test)]
mod listener_edges {
    use opcov_php::{Index, Project, Request, Resolution};

    use crate::fixture::fixture_copy;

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
        let root = fixture_copy("project", name);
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
                .map(|target| return target.parse().unwrap())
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
        "method App\\Shop\\PlacedListener::handle",
        "method App\\Shop\\ShippedListener::handle",
        "method App\\Shop\\RefundedListener::handle",
        "method App\\Shop\\LateListener::handle",
        "method App\\Shop\\CachedListener::handle",
        "method App\\Shop\\PaidSubscriber::onPaid",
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
    fn a_dispatched_variable_reaches_the_listeners_of_every_class_it_may_hold() {
        let index = index(
            "listener-edges-variable",
            &[
                (
                    "app/Shop/Fires.php",
                    "<?php

namespace App\\Shop;

use Illuminate\\Support\\Facades\\Event;

class BaseEvent
{
}

final class SpecificEvent extends BaseEvent
{
}

final class SpecificListener
{
    public function handle(SpecificEvent $event): void {}
}

final class Fires
{
    public function shipped(OrderShipped $event): void
    {
        event($event);
        Event::dispatch($event);
    }

    public function based(BaseEvent $event): void
    {
        event($event);
    }
}
",
                ),
                (
                    "app/Providers/AppServiceProvider.php",
                    "<?php

namespace App\\Providers;

use App\\Shop\\SpecificEvent;
use App\\Shop\\SpecificListener;
use Illuminate\\Support\\Facades\\Event;
use Illuminate\\Support\\ServiceProvider;

class AppServiceProvider extends ServiceProvider
{
    public function boot(): void
    {
        Event::listen(SpecificEvent::class, SpecificListener::class);
    }
}
",
                ),
            ],
        );
        assert_eq!(
            uses(
                &index,
                &[
                    "method App\\Shop\\ShippedListener::handle",
                    "method App\\Shop\\SpecificListener::handle"
                ]
            ),
            vec![
                typed("app/Shop/Creates.php:8 method App\\Shop\\ShippedListener::handle"),
                typed("app/Shop/Fires.php:24 method App\\Shop\\ShippedListener::handle"),
                typed("app/Shop/Fires.php:25 method App\\Shop\\ShippedListener::handle"),
                by_name("app/Shop/Fires.php:30 method App\\Shop\\SpecificListener::handle"),
            ],
            "Laravel names an object event by its class, so a dispatched variable reaches the listeners of its type, \
             and those of its subclasses by name"
        );
    }

    #[test]
    fn a_function_listens_as_a_first_class_callable_and_through_its_closures() {
        let index = index(
            "listener-edges-functions",
            &[
                (
                    "app/Shop/functions.php",
                    "<?php

namespace App\\Shop;

use Illuminate\\Support\\Facades\\Event;

function notify_placed(OrderPlaced $event): void
{
}

function wire_shipping(): void
{
    Event::listen(function (OrderShipped $event): void {
    });
}

function unrelated(OrderPaid $event): void
{
}
",
                ),
                (
                    "app/Providers/AppServiceProvider.php",
                    "<?php

namespace App\\Providers;

use App\\Shop\\OrderPlaced;
use Illuminate\\Support\\Facades\\Event;
use Illuminate\\Support\\ServiceProvider;

use function App\\Shop\\notify_placed;

class AppServiceProvider extends ServiceProvider
{
    public function boot(): void
    {
        Event::listen(OrderPlaced::class, notify_placed(...));
    }
}
",
                ),
            ],
        );
        assert_eq!(
            uses(
                &index,
                &[
                    "function App\\Shop\\notify_placed",
                    "function App\\Shop\\wire_shipping",
                    "function App\\Shop\\unrelated"
                ]
            ),
            vec![
                typed("app/Shop/Creates.php:7 function App\\Shop\\notify_placed"),
                typed("app/Shop/Creates.php:8 function App\\Shop\\wire_shipping"),
            ],
            "a function handed as notify_placed(...) is the listener, and a closure registered inside a function \
             runs that function's code; a function nothing registers hears nothing"
        );
    }

    #[test]
    fn observers_hear_custom_observable_events_where_the_model_fires_them() {
        let index = index(
            "listener-edges-observables",
            &[
                (
                    "app/Shop/Post.php",
                    "<?php

namespace App\\Shop;

use Illuminate\\Database\\Eloquent\\Model;

class Post extends Model
{
    protected $observables = ['archived'];

    public function __construct(array $attributes = [])
    {
        $this->addObservableEvents('featured');
    }

    public function archive(): void
    {
        $this->fireModelEvent('archived', false);
    }

    public function feature(): void
    {
        $this->fireModelEvent('featured');
    }

    public function publish(): void
    {
        $this->fireModelEvent('published');
    }
}
",
                ),
                (
                    "app/Shop/PostObserver.php",
                    "<?php

namespace App\\Shop;

final class PostObserver
{
    public function archived(Post $post): void {}
    public function featured(Post $post): void {}
    public function published(Post $post): void {}
}
",
                ),
                (
                    "app/Shop/Archiver.php",
                    "<?php

namespace App\\Shop;

final class Archiver
{
    public function run(Post $post): void
    {
        $post->archive();
        $post->feature();
        $post->publish();
    }
}
",
                ),
                (
                    "app/Providers/AppServiceProvider.php",
                    "<?php

namespace App\\Providers;

use App\\Shop\\Post;
use App\\Shop\\PostObserver;
use Illuminate\\Support\\ServiceProvider;

class AppServiceProvider extends ServiceProvider
{
    public function boot(): void
    {
        Post::observe(PostObserver::class);
    }
}
",
                ),
            ],
        );
        assert_eq!(
            uses(
                &index,
                &[
                    "method App\\Shop\\PostObserver::archived",
                    "method App\\Shop\\PostObserver::featured",
                    "method App\\Shop\\PostObserver::published"
                ]
            ),
            vec![
                typed("app/Shop/Archiver.php:9 method App\\Shop\\PostObserver::archived"),
                typed("app/Shop/Archiver.php:10 method App\\Shop\\PostObserver::featured"),
            ],
            "observe() registers an observer method for each event in $observables or added in the constructor, and \
             fireModelEvent() in a model method fires it where that method is called; an event that is not observable \
             registers nothing"
        );
    }

    #[test]
    fn an_overridden_get_observable_events_decides_which_observer_methods_register() {
        let index = index(
            "listener-edges-observable-override",
            &[
                (
                    "app/Shop/Post.php",
                    "<?php

namespace App\\Shop;

use Illuminate\\Database\\Eloquent\\Model;

class Post extends Model
{
    protected $observables = ['archived'];

    public function getObservableEvents()
    {
        return ['shelved'];
    }

    public function archive(): void
    {
        $this->fireModelEvent('archived');
    }

    public function shelve(): void
    {
        $this->fireModelEvent('shelved');
    }
}
",
                ),
                (
                    "app/Shop/PostObserver.php",
                    "<?php

namespace App\\Shop;

final class PostObserver
{
    public function archived(Post $post): void {}
    public function shelved(Post $post): void {}
}
",
                ),
                (
                    "app/Shop/Archiver.php",
                    "<?php

namespace App\\Shop;

final class Archiver
{
    public function run(Post $post): void
    {
        $post->archive();
        $post->shelve();
    }
}
",
                ),
                (
                    "app/Providers/AppServiceProvider.php",
                    "<?php

namespace App\\Providers;

use App\\Shop\\Post;
use App\\Shop\\PostObserver;
use Illuminate\\Support\\ServiceProvider;

class AppServiceProvider extends ServiceProvider
{
    public function boot(): void
    {
        Post::observe(PostObserver::class);
    }
}
",
                ),
            ],
        );
        assert_eq!(
            uses(
                &index,
                &[
                    "method App\\Shop\\PostObserver::archived",
                    "method App\\Shop\\PostObserver::shelved"
                ]
            ),
            vec![typed(
                "app/Shop/Archiver.php:10 method App\\Shop\\PostObserver::shelved"
            )],
            "registerObserver() asks getObservableEvents(), so an override's returned array is the observable list"
        );
    }

    #[test]
    fn a_provider_without_listens_registers_nothing() {
        let index = index(
            "listener-edges-no-listens",
            &[(
                "vendor/laravel/framework/src/Illuminate/Foundation/Support/Providers/EventServiceProvider.php",
                "<?php

namespace Illuminate\\Foundation\\Support\\Providers;

use Illuminate\\Support\\ServiceProvider;

class EventServiceProvider extends ServiceProvider
{
    protected $listen = [];

    protected $subscribe = [];
}
",
            )],
        );
        assert_eq!(
            uses(
                &index,
                &[
                    "method App\\Shop\\PlacedListener::handle",
                    "method App\\Shop\\ShippedListener::handle",
                    "method App\\Shop\\LateListener::handle"
                ]
            ),
            Vec::<(String, Resolution)>::new(),
            "calling a missing listens() is a fatal error, so the provider's $listen registers no listener"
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
            uses(&index, &["method App\\Listeners\\DefaultListener::handle"]),
            vec![by_name(
                "app/Shop/Creates.php:8 method App\\Listeners\\DefaultListener::handle"
            )],
            "a guessClassNamesUsing() callback decides at runtime which class each discovered file names"
        );
    }
}

#[cfg(test)]
#[path = "support/fixture.rs"]
mod fixture;

#[cfg(test)]
mod listeners {
    use opcov_php::{Index, Project, Request, Resolution};

    use crate::fixture::fixture_copy;

    const EVENTS: (&str, &str) = (
        "app/Shop/Events.php",
        "<?php

namespace App\\Shop;

class Client
{
}

class FilterSaved
{
}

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

interface OrderEvent
{
}

class OrderArchived implements OrderEvent
{
}

class SubOrderPlaced extends OrderPlaced
{
}
",
    );

    fn index(name: &str, files: &[(&str, &str)]) -> Index {
        let root = fixture_copy("project", name);
        for (path, source) in files.iter().chain([&EVENTS]) {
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

    fn registering(classes: &[&str]) -> String {
        let listed: String = [
            "App\\Providers\\AppServiceProvider",
            "App\\Providers\\EventServiceProvider",
        ]
        .iter()
        .chain(classes)
        .map(|class| return format!("    {class}::class,\n"))
        .collect();
        return format!("<?php\n\nreturn [\n{listed}];\n");
    }

    fn provider(subscribers: &str, listen: &str) -> String {
        return format!(
            "<?php

namespace App\\Shop;

use Illuminate\\Foundation\\Support\\Providers\\EventServiceProvider;

final class ShopEvents extends EventServiceProvider
{{
    protected $subscribe = [{subscribers}];

    protected $listen = [{listen}];
}}
"
        );
    }

    #[test]
    fn a_public_helper_on_a_subscriber_is_no_listener_and_a_mapped_object_typed_method_is() {
        let provider = provider("FilterDisplaySubscriber::class", "");
        let shop_providers = registering(&["App\\Shop\\ShopEvents"]);
        let index = index(
            "listeners-issue-72",
            &[
                ("app/Shop/ShopEvents.php", &provider),
                ("bootstrap/providers.php", &shop_providers),
                (
                    "app/Shop/FilterDisplaySubscriber.php",
                    "<?php

namespace App\\Shop;

final class FilterDisplaySubscriber
{
    public function subscribe(): array
    {
        return [FilterSaved::class => 'onSaved'];
    }

    public function onSaved(object $event): void
    {
    }

    public function cleanup(Client $client): void
    {
    }
}
",
                ),
                (
                    "app/Shop/NotASubscriber.php",
                    "<?php

namespace App\\Shop;

final class NotASubscriber
{
    public function check(Client $client): void
    {
        $this->subscribe(1);
    }

    private function subscribe(int $mode): void
    {
    }
}
",
                ),
                (
                    "app/Shop/Creates.php",
                    "<?php

namespace App\\Shop;

final class Creates
{
    public function run(): void
    {
        new Client();
        new FilterSaved();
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
                    "method App\\Shop\\FilterDisplaySubscriber::onSaved",
                    "method App\\Shop\\FilterDisplaySubscriber::cleanup",
                    "method App\\Shop\\NotASubscriber::check",
                ]
            ),
            vec![typed(
                "app/Shop/Creates.php:10 method App\\Shop\\FilterDisplaySubscriber::onSaved"
            )],
            "only the mapped method listens, though its parameter is object; the helper's Client parameter and a non-Laravel subscribe() are no events"
        );
    }

    #[test]
    fn every_form_of_the_subscribe_array_maps_its_listeners() {
        let provider = provider("ArraySubscriber::class", "");
        let shop_providers = registering(&["App\\Shop\\ShopEvents"]);
        let index = index(
            "listeners-array",
            &[
                ("app/Shop/ShopEvents.php", &provider),
                ("bootstrap/providers.php", &shop_providers),
                (
                    "app/Shop/ArraySubscriber.php",
                    "<?php

namespace App\\Shop;

final class ArraySubscriber
{
    public function subscribe($events): array
    {
        return array(
            OrderPlaced::class => ['first', 'second'],
            OrderShipped::class => [[self::class, 'third'], [static::class, 'fourth'], [__CLASS__, 'fifth']],
            OrderPaid::class => ArraySubscriber::class . '@sixth',
            OrderRefunded::class => [ArraySubscriber::class, 'seventh'],
            OrderArchived::class => function (OrderArchived $event) {
                $this->eighth();
            },
        );
    }

    public function first(): void {}
    public function second(): void {}
    public function third(): void {}
    public function fourth(): void {}
    public function fifth(): void {}
    public function sixth(): void {}
    public function seventh(): void {}
    public function eighth(): void {}
    public function __invoke(): void {}
}
",
                ),
                (
                    "app/Shop/Creates.php",
                    "<?php

namespace App\\Shop;

final class Creates
{
    public function placed(): void { new OrderPlaced(); }
    public function shipped(): void { new OrderShipped(); }
    public function paid(): void { new OrderPaid(); }
    public function refunded(): void { new OrderRefunded(); }
    public function archived(): void { new OrderArchived(); }
}
",
                ),
            ],
        );
        assert_eq!(
            uses(
                &index,
                &[
                    "method App\\Shop\\ArraySubscriber::first",
                    "method App\\Shop\\ArraySubscriber::second",
                    "method App\\Shop\\ArraySubscriber::third",
                    "method App\\Shop\\ArraySubscriber::fourth",
                    "method App\\Shop\\ArraySubscriber::fifth",
                    "method App\\Shop\\ArraySubscriber::sixth",
                    "method App\\Shop\\ArraySubscriber::seventh",
                    "method App\\Shop\\ArraySubscriber::subscribe",
                    "method App\\Shop\\ArraySubscriber::__invoke",
                ]
            ),
            vec![
                typed("app/Shop/Creates.php:7 method App\\Shop\\ArraySubscriber::first"),
                typed("app/Shop/Creates.php:7 method App\\Shop\\ArraySubscriber::second"),
                typed("app/Shop/Creates.php:8 method App\\Shop\\ArraySubscriber::fifth"),
                typed("app/Shop/Creates.php:8 method App\\Shop\\ArraySubscriber::fourth"),
                typed("app/Shop/Creates.php:8 method App\\Shop\\ArraySubscriber::third"),
                typed("app/Shop/Creates.php:9 method App\\Shop\\ArraySubscriber::sixth"),
                typed("app/Shop/Creates.php:10 method App\\Shop\\ArraySubscriber::__invoke"),
                typed("app/Shop/Creates.php:10 method App\\Shop\\ArraySubscriber::seventh"),
                typed("app/Shop/Creates.php:11 method App\\Shop\\ArraySubscriber::subscribe"),
            ],
            "a list of names, callable arrays with self, static and __CLASS__, a Class@method string and a closure listen; \
             a bare [Class, 'method'] value is two listeners as Arr::wrap makes it, the class string resolving to __invoke"
        );
    }

    #[test]
    fn listen_calls_and_built_up_maps_in_subscribe_keep_each_event_with_its_method() {
        let provider = provider("BuiltSubscriber::class", "");
        let shop_providers = registering(&["App\\Shop\\ShopEvents"]);
        let index = index(
            "listeners-built",
            &[
                ("app/Shop/ShopEvents.php", &provider),
                ("bootstrap/providers.php", &shop_providers),
                (
                    "app/Shop/BuiltSubscriber.php",
                    "<?php

namespace App\\Shop;

use Illuminate\\Contracts\\Events\\Dispatcher;

final class BuiltSubscriber
{
    private const PAIRS = [OrderPlaced::class => 'placed', OrderShipped::class => 'shipped'];

    private const ALL = [OrderPaid::class, OrderRefunded::class];

    public function subscribe(Dispatcher $events): array
    {
        foreach (self::PAIRS as $event => $method) {
            $events->listen($event, [self::class, $method]);
        }
        foreach (self::ALL as $event) {
            $events->listen($event, $this->money(...));
        }
        $events->listen([OrderPlaced::class, OrderArchived::class], 'App\\\\Shop\\\\BuiltSubscriber@both');
        $map = [];
        for ($i = 0; $i < count(self::ALL); $i++) {
            $map[self::ALL[$i]][] = 'looped';
        }
        if (random_int(0, 1) === 1) {
            $map[SubOrderPlaced::class] = 'branch';
        }
        $map[] = 'ignored';
        return array_merge($map, [...['App\\\\Shop\\\\OrderArchived' => 'spread']]);
    }

    public function placed(): void {}
    public function shipped(): void {}
    public function money(): void {}
    public function both(): void {}
    public function looped(): void {}
    public function branch(): void {}
    public function spread(): void {}
}
",
                ),
                (
                    "app/Shop/Creates.php",
                    "<?php

namespace App\\Shop;

final class Creates
{
    public function placed(): void { new OrderPlaced(); }
    public function shipped(): void { new OrderShipped(); }
    public function paid(): void { new OrderPaid(); }
    public function archived(): void { new OrderArchived(); }
    public function sub(): void { new SubOrderPlaced(); }
}
",
                ),
            ],
        );
        assert_eq!(
            uses(
                &index,
                &[
                    "method App\\Shop\\BuiltSubscriber::placed",
                    "method App\\Shop\\BuiltSubscriber::shipped",
                    "method App\\Shop\\BuiltSubscriber::money",
                    "method App\\Shop\\BuiltSubscriber::both",
                    "method App\\Shop\\BuiltSubscriber::looped",
                    "method App\\Shop\\BuiltSubscriber::branch",
                    "method App\\Shop\\BuiltSubscriber::spread",
                ]
            ),
            vec![
                typed("app/Shop/BuiltSubscriber.php:16 method App\\Shop\\BuiltSubscriber::placed"),
                typed("app/Shop/BuiltSubscriber.php:16 method App\\Shop\\BuiltSubscriber::shipped"),
                typed("app/Shop/BuiltSubscriber.php:19 method App\\Shop\\BuiltSubscriber::money"),
                typed("app/Shop/BuiltSubscriber.php:21 method App\\Shop\\BuiltSubscriber::both"),
                typed("app/Shop/Creates.php:7 method App\\Shop\\BuiltSubscriber::both"),
                typed("app/Shop/Creates.php:7 method App\\Shop\\BuiltSubscriber::placed"),
                typed("app/Shop/Creates.php:8 method App\\Shop\\BuiltSubscriber::shipped"),
                typed("app/Shop/Creates.php:9 method App\\Shop\\BuiltSubscriber::looped"),
                typed("app/Shop/Creates.php:9 method App\\Shop\\BuiltSubscriber::money"),
                typed("app/Shop/Creates.php:10 method App\\Shop\\BuiltSubscriber::both"),
                typed("app/Shop/Creates.php:10 method App\\Shop\\BuiltSubscriber::spread"),
                typed("app/Shop/Creates.php:11 method App\\Shop\\BuiltSubscriber::branch"),
            ],
            "a loop over a constant map keeps each event with its own method, a loop over a list, an array of events, \
             a Class@method string, a first-class callable, a map built in a for loop and a branch, a spread and array_merge all register; \
             each listener passed to the typed dispatcher is also a callable use where it is written"
        );
    }

    #[test]
    fn an_inherited_subscribe_maps_the_registered_child_and_parent_subscribe_is_merged() {
        let provider = provider("ChildSubscriber::class, OverridingSubscriber::class", "");
        let shop_providers = registering(&["App\\Shop\\ShopEvents"]);
        let index = index(
            "listeners-inherited",
            &[
                ("app/Shop/ShopEvents.php", &provider),
                ("bootstrap/providers.php", &shop_providers),
                (
                    "app/Shop/BaseSubscriber.php",
                    "<?php

namespace App\\Shop;

abstract class BaseSubscriber
{
    public function subscribe($events): array
    {
        $events->listen(OrderShipped::class, [static::class, 'shipped']);
        return [OrderPlaced::class => 'placed'];
    }

    public function placed(): void {}
    public function shipped(): void {}
}
",
                ),
                (
                    "app/Shop/ChildSubscriber.php",
                    "<?php

namespace App\\Shop;

final class ChildSubscriber extends BaseSubscriber
{
}
",
                ),
                (
                    "app/Shop/OverridingSubscriber.php",
                    "<?php

namespace App\\Shop;

final class OverridingSubscriber extends BaseSubscriber
{
    public function subscribe($events): array
    {
        return array_merge(parent::subscribe($events), [OrderPaid::class => 'paid']);
    }

    public function placed(): void {}
    public function paid(): void {}
}
",
                ),
                (
                    "app/Shop/Creates.php",
                    "<?php

namespace App\\Shop;

final class Creates
{
    public function placed(): void { new OrderPlaced(); }
    public function shipped(): void { new OrderShipped(); }
    public function paid(): void { new OrderPaid(); }
}
",
                ),
            ],
        );
        assert_eq!(
            uses(
                &index,
                &[
                    "method App\\Shop\\BaseSubscriber::placed",
                    "method App\\Shop\\BaseSubscriber::shipped",
                    "method App\\Shop\\OverridingSubscriber::placed",
                    "method App\\Shop\\OverridingSubscriber::paid",
                ]
            ),
            vec![
                by_name("app/Shop/BaseSubscriber.php:9 method App\\Shop\\BaseSubscriber::shipped"),
                typed("app/Shop/Creates.php:7 method App\\Shop\\BaseSubscriber::placed"),
                typed("app/Shop/Creates.php:7 method App\\Shop\\OverridingSubscriber::placed"),
                typed("app/Shop/Creates.php:8 method App\\Shop\\BaseSubscriber::shipped"),
                typed("app/Shop/Creates.php:9 method App\\Shop\\OverridingSubscriber::paid"),
            ],
            "the child runs the parent's subscribe with static bound to itself, reaching the parent's methods it inherits, \
             and an override merging parent::subscribe() keeps the parent's map for its own override; \
             the listener passed to the untyped $events is a callable use by name only"
        );
    }

    #[test]
    fn string_wildcard_and_eloquent_events_reach_their_dispatches_and_model_calls() {
        let provider = provider("NamedSubscriber::class", "");
        let shop_providers = registering(&["App\\Shop\\ShopEvents"]);
        let index = index(
            "listeners-named",
            &[
                ("app/Shop/ShopEvents.php", &provider),
                ("bootstrap/providers.php", &shop_providers),
                (
                    "app/Shop/NamedSubscriber.php",
                    "<?php

namespace App\\Shop;

final class NamedSubscriber
{
    public function subscribe(): array
    {
        return [
            'order.cancelled' => 'cancelled',
            'App\\\\Shop\\\\Order*' => 'anyOrder',
            'eloquent.saved: App\\\\Models\\\\Post' => 'postSaved',
            'eloquent.delet*: App\\\\Models\\\\*' => 'deleting',
        ];
    }

    public function cancelled(): void {}
    public function anyOrder(): void {}
    public function postSaved(): void {}
    public function deleting(): void {}
}
",
                ),
                (
                    "app/Shop/Fires.php",
                    "<?php

namespace App\\Shop;

use App\\Models\\Comment;
use App\\Models\\Post;
use Illuminate\\Support\\Facades\\Event;

final class Fires
{
    public function run(Post $post, Comment $comment): void
    {
        event('order.cancelled');
        Event::dispatch('order.cancelled');
        event('order.other');
        new OrderShipped();
        new FilterSaved();
        $post->save();
        $comment->save();
        $comment->delete();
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
                    "method App\\Shop\\NamedSubscriber::cancelled",
                    "method App\\Shop\\NamedSubscriber::anyOrder",
                    "method App\\Shop\\NamedSubscriber::postSaved",
                    "method App\\Shop\\NamedSubscriber::deleting",
                ]
            ),
            vec![
                typed("app/Shop/Fires.php:13 method App\\Shop\\NamedSubscriber::cancelled"),
                typed("app/Shop/Fires.php:14 method App\\Shop\\NamedSubscriber::cancelled"),
                typed("app/Shop/Fires.php:16 method App\\Shop\\NamedSubscriber::anyOrder"),
                typed("app/Shop/Fires.php:18 method App\\Shop\\NamedSubscriber::postSaved"),
                typed("app/Shop/Fires.php:20 method App\\Shop\\NamedSubscriber::deleting"),
            ],
            "a string event is heard where it is dispatched by name, a class wildcard where a matching class is created, \
             and eloquent events, exact or wildcard, on the calls that fire them on their model"
        );
    }

    #[test]
    fn the_listen_property_and_listen_calls_anywhere_register_class_callable_and_closure_listeners()
    {
        let provider = provider(
            "",
            "OrderPlaced::class => [PlacedListener::class, 'App\\\\Shop\\\\PlacedListener@audit', [PlacedListener::class, 'notify']], OrderShipped::class => [InvokedListener::class]",
        );
        let shop_providers = registering(&["App\\Shop\\ShopEvents", "App\\Shop\\Booting"]);
        let index = index(
            "listeners-listen",
            &[
                ("app/Shop/ShopEvents.php", &provider),
                ("bootstrap/providers.php", &shop_providers),
                (
                    "app/Shop/PlacedListener.php",
                    "<?php

namespace App\\Shop;

final class PlacedListener
{
    public function handle(OrderPlaced $event): void {}
    public function audit(OrderPlaced $event): void {}
    public function notify(OrderPlaced $event): void {}
    public function unrelated(OrderPlaced $event): void {}
}
",
                ),
                (
                    "app/Shop/InvokedListener.php",
                    "<?php

namespace App\\Shop;

final class InvokedListener
{
    public function __invoke(OrderShipped $event): void {}
    public function paid(OrderPaid $event): void {}
}
",
                ),
                (
                    "app/Shop/Booting.php",
                    "<?php

namespace App\\Shop;

use Illuminate\\Contracts\\Events\\Dispatcher;
use Illuminate\\Support\\Facades\\Event;
use Illuminate\\Support\\ServiceProvider;

use function Illuminate\\Events\\queueable;

final class Booting extends ServiceProvider
{
    public function boot(Dispatcher $events): void
    {
        Event::listen(OrderPaid::class, [InvokedListener::class, 'paid']);
        $events->listen(function (OrderRefunded|OrderArchived $event): void {
        });
        app('events')->listen(queueable(function (FilterSaved $event): void {
        }));
    }
}
",
                ),
                (
                    "app/Shop/Creates.php",
                    "<?php

namespace App\\Shop;

final class Creates
{
    public function placed(): void { new OrderPlaced(); }
    public function shipped(): void { new OrderShipped(); }
    public function paid(): void { new OrderPaid(); }
    public function refunded(): void { new OrderRefunded(); }
    public function saved(): void { new FilterSaved(); }
}
",
                ),
            ],
        );
        assert_eq!(
            uses(
                &index,
                &[
                    "method App\\Shop\\PlacedListener::handle",
                    "method App\\Shop\\PlacedListener::audit",
                    "method App\\Shop\\PlacedListener::notify",
                    "method App\\Shop\\PlacedListener::unrelated",
                    "method App\\Shop\\InvokedListener::__invoke",
                    "method App\\Shop\\InvokedListener::paid",
                    "method App\\Shop\\Booting::boot",
                ]
            ),
            vec![
                typed("app/Shop/Booting.php:15 method App\\Shop\\InvokedListener::paid"),
                typed("app/Shop/Creates.php:7 method App\\Shop\\PlacedListener::audit"),
                typed("app/Shop/Creates.php:7 method App\\Shop\\PlacedListener::handle"),
                typed("app/Shop/Creates.php:7 method App\\Shop\\PlacedListener::notify"),
                typed("app/Shop/Creates.php:8 method App\\Shop\\InvokedListener::__invoke"),
                typed("app/Shop/Creates.php:9 method App\\Shop\\InvokedListener::paid"),
                typed("app/Shop/Creates.php:10 method App\\Shop\\Booting::boot"),
                typed("app/Shop/Creates.php:11 method App\\Shop\\Booting::boot"),
            ],
            "a class listener is its handle, or __invoke without one; Class@method and [Class, method] name the method; \
             the facade, a typed dispatcher and app('events') register, and a closure, queued or not, listens from the member it is written in to its parameter's types; \
             the [Class, method] passed to the facade's callable parameter is also a use where it is written"
        );
    }

    #[test]
    fn discovery_registers_handle_methods_of_listeners_in_the_configured_directories() {
        let index = index(
            "listeners-discovery",
            &[
                (
                    "bootstrap/app.php",
                    "<?php

use Illuminate\\Foundation\\Application;

return Application::configure(basePath: dirname(__DIR__))
    ->withRouting()
    ->withEvents([__DIR__.'/../app/Shop/Discovered'])
    ->create();
",
                ),
                (
                    "app/Shop/Discovered/OrderListener.php",
                    "<?php

namespace App\\Shop\\Discovered;

use App\\Shop\\OrderPaid;
use App\\Shop\\OrderPlaced;
use App\\Shop\\OrderShipped;

final class OrderListener
{
    public function handle(OrderPlaced $event): void {}
    public function handleShipped(OrderShipped|OrderPaid $event): void {}
    public function onPaid(OrderPaid $event): void {}
}
",
                ),
                (
                    "app/Shop/Elsewhere/OrderListener.php",
                    "<?php

namespace App\\Shop\\Elsewhere;

use App\\Shop\\OrderPlaced;

final class OrderListener
{
    public function handle(OrderPlaced $event): void {}
}
",
                ),
                (
                    "app/Shop/Creates.php",
                    "<?php

namespace App\\Shop;

final class Creates
{
    public function placed(): void { new OrderPlaced(); }
    public function paid(): void { new OrderPaid(); }
}
",
                ),
            ],
        );
        assert_eq!(
            uses(
                &index,
                &[
                    "method App\\Shop\\Discovered\\OrderListener::handle",
                    "method App\\Shop\\Discovered\\OrderListener::handleShipped",
                    "method App\\Shop\\Discovered\\OrderListener::onPaid",
                    "method App\\Shop\\Elsewhere\\OrderListener::handle",
                ]
            ),
            vec![
                typed("app/Shop/Creates.php:7 method App\\Shop\\Discovered\\OrderListener::handle"),
                typed(
                    "app/Shop/Creates.php:8 method App\\Shop\\Discovered\\OrderListener::handleShipped"
                ),
            ],
            "in the configured directory handle* methods listen to each class of their first parameter; \
             other names and listeners outside the directory do not"
        );
    }

    #[test]
    fn disabled_discovery_registers_nothing() {
        let index = index(
            "listeners-no-discovery",
            &[
                (
                    "bootstrap/app.php",
                    "<?php

use Illuminate\\Foundation\\Application;

return Application::configure(basePath: dirname(__DIR__))
    ->withEvents(false)
    ->create();
",
                ),
                (
                    "app/Listeners/OrderListener.php",
                    "<?php

namespace App\\Listeners;

use App\\Shop\\OrderPlaced;

final class OrderListener
{
    public function handle(OrderPlaced $event): void {}
}
",
                ),
                (
                    "app/Shop/Creates.php",
                    "<?php

namespace App\\Shop;

final class Creates
{
    public function placed(): void { new OrderPlaced(); }
}
",
                ),
            ],
        );
        assert!(
            uses(&index, &["method App\\Listeners\\OrderListener::handle"]).is_empty(),
            "withEvents(false) turns discovery of app/Listeners off"
        );
    }

    #[test]
    fn a_registration_opcov_cannot_resolve_is_reported_by_name() {
        let provider = provider("OpaqueSubscriber::class", "");
        let shop_providers = registering(&["App\\Shop\\ShopEvents"]);
        let index = index(
            "listeners-unresolved",
            &[
                ("app/Shop/ShopEvents.php", &provider),
                ("bootstrap/providers.php", &shop_providers),
                (
                    "app/Shop/OpaqueSubscriber.php",
                    "<?php

namespace App\\Shop;

final class OpaqueSubscriber
{
    public function subscribe($events): void
    {
        $events->listen($this->configured(), [self::class, 'configured']);
    }

    public function configured(): mixed
    {
        return getenv('ORDER_EVENTS');
    }

    public function helper(Client $client): void {}
}
",
                ),
                (
                    "app/Shop/Fires.php",
                    "<?php

namespace App\\Shop;

final class Fires
{
    public function run(): void
    {
        event(new OrderPlaced());
        new Client();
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
                    "method App\\Shop\\OpaqueSubscriber::configured",
                    "method App\\Shop\\OpaqueSubscriber::helper",
                ]
            ),
            vec![
                by_name("app/Shop/Fires.php:9 method App\\Shop\\OpaqueSubscriber::configured"),
                typed(
                    "app/Shop/OpaqueSubscriber.php:9 method App\\Shop\\OpaqueSubscriber::configured"
                ),
            ],
            "a listener whose events opcov cannot read is a consumer by name of every dispatch, and its helper is still no listener"
        );
    }

    const MAPPED: &str = "<?php

namespace App\\Shop;

final class MappedSubscriber
{
    public function subscribe(): array
    {
        return [OrderPlaced::class => 'placed', OrderEvent::class => 'any'];
    }

    public function placed(): void {}
    public function any(): void {}
}
";

    const CREATES: &str = "<?php

namespace App\\Shop;

final class Creates
{
    public function placed(): void { new OrderPlaced(); }
    public function archived(): void { new OrderArchived(); }
}
";

    fn mapped(name: &str, registration: &str) -> Vec<(String, Resolution)> {
        let index = index(
            name,
            &[
                ("app/Shop/MappedSubscriber.php", MAPPED),
                ("app/Shop/Creates.php", CREATES),
                ("app/Shop/Registers.php", registration),
            ],
        );
        return uses(
            &index,
            &[
                "method App\\Shop\\MappedSubscriber::placed",
                "method App\\Shop\\MappedSubscriber::any",
            ],
        );
    }

    #[test]
    fn a_subscriber_listens_only_once_it_is_registered_by_any_of_laravels_calls() {
        let heard = vec![
            typed("app/Shop/Creates.php:7 method App\\Shop\\MappedSubscriber::placed"),
            typed("app/Shop/Creates.php:8 method App\\Shop\\MappedSubscriber::any"),
        ];
        for (name, boot) in [
            (
                "listeners-facade-subscribe",
                "Event::subscribe(MappedSubscriber::class);",
            ),
            (
                "listeners-dispatcher-subscribe",
                "$events->subscribe(new MappedSubscriber());",
            ),
            (
                "listeners-app-subscribe",
                "app('events')->subscribe(MappedSubscriber::class);",
            ),
        ] {
            let registration = format!(
                "<?php

namespace App\\Shop;

use Illuminate\\Contracts\\Events\\Dispatcher;
use Illuminate\\Support\\Facades\\Event;

final class Registers
{{
    public function boot(Dispatcher $events): void
    {{
        {boot}
    }}
}}
"
            );
            assert_eq!(
                mapped(name, &registration),
                heard,
                "{boot} registers the subscriber, and an interface event is heard where an implementing class is created"
            );
        }
        assert!(
            mapped(
                "listeners-unregistered",
                "<?php

namespace App\\Shop;

final class Registers
{
}
"
            )
            .is_empty(),
            "a subscriber nobody registers maps nothing"
        );
    }

    #[test]
    fn a_subscriber_registration_opcov_cannot_resolve_makes_every_subscriber_a_listener_by_name() {
        assert_eq!(
            mapped(
                "listeners-unknown-subscriber",
                "<?php

namespace App\\Shop;

use Illuminate\\Support\\Facades\\Event;

final class Registers
{
    public function boot(): void
    {
        Event::subscribe(getenv('SUBSCRIBER'));
    }
}
"
            ),
            vec![
                by_name("app/Shop/Creates.php:7 method App\\Shop\\MappedSubscriber::placed"),
                by_name("app/Shop/Creates.php:8 method App\\Shop\\MappedSubscriber::any"),
            ],
            "the subscriber registered from the environment could be any class with a subscribe method"
        );
    }

    #[test]
    fn a_provider_that_discovers_reads_its_own_directories_and_the_listeners_choice() {
        let shop_providers = registering(&["App\\Shop\\ShopEvents"]);
        let index = index(
            "listeners-provider-discovery",
            &[
                (
                    "app/Shop/ShopEvents.php",
                    "<?php

namespace App\\Shop;

use Illuminate\\Foundation\\Support\\Providers\\EventServiceProvider;

final class ShopEvents extends EventServiceProvider
{
    public function shouldDiscoverEvents()
    {
        return true;
    }

    protected function discoverEventsWithin()
    {
        return [app_path('Shop/Found')];
    }
}
",
                ),
                (
                    "app/Shop/Found/Kept.php",
                    "<?php

namespace App\\Shop\\Found;

use App\\Shop\\OrderPlaced;

final class Kept
{
    public function __invoke(OrderPlaced $event): void {}
}
",
                ),
                (
                    "app/Shop/Found/Opted.php",
                    "<?php

namespace App\\Shop\\Found;

use App\\Shop\\OrderPlaced;
use Illuminate\\Contracts\\Events\\ShouldBeDiscovered;

final class Opted implements ShouldBeDiscovered
{
    public static function shouldBeDiscovered(): bool
    {
        return false;
    }

    public function handle(OrderPlaced $event): void {}
}
",
                ),
                (
                    "app/Listeners/Default.php",
                    "<?php

namespace App\\Listeners;

use App\\Shop\\OrderPlaced;

final class DefaultListener
{
    public function handle(OrderPlaced $event): void {}
}
",
                ),
                (
                    "bootstrap/app.php",
                    "<?php

use Illuminate\\Foundation\\Application;

return Application::configure(basePath: dirname(__DIR__))
    ->withEvents(false)
    ->create();
",
                ),
                ("bootstrap/providers.php", &shop_providers),
                ("app/Shop/Creates.php", CREATES),
            ],
        );
        assert_eq!(
            uses(
                &index,
                &[
                    "method App\\Shop\\Found\\Kept::__invoke",
                    "method App\\Shop\\Found\\Opted::handle",
                    "method App\\Listeners\\DefaultListener::handle",
                ]
            ),
            vec![typed(
                "app/Shop/Creates.php:7 method App\\Shop\\Found\\Kept::__invoke"
            )],
            "the provider discovers its own directory only, withEvents(false) turns the framework's discovery of \
             app/Listeners off, and a listener that declines discovery is skipped"
        );
    }

    #[test]
    fn the_default_framework_discovery_reads_app_listeners() {
        let index = index(
            "listeners-default-discovery",
            &[
                (
                    "bootstrap/app.php",
                    "<?php

use Illuminate\\Foundation\\Application;

return Application::configure(basePath: dirname(__DIR__))->create();
",
                ),
                (
                    "app/Listeners/DefaultListener.php",
                    "<?php

namespace App\\Listeners;

use App\\Shop\\OrderPlaced;

final class DefaultListener
{
    public function handle(OrderPlaced $event): void {}
}
",
                ),
                ("app/Shop/Creates.php", CREATES),
            ],
        );
        assert_eq!(
            uses(&index, &["method App\\Listeners\\DefaultListener::handle"]),
            vec![typed(
                "app/Shop/Creates.php:7 method App\\Listeners\\DefaultListener::handle"
            )],
            "Application::configure() turns discovery of app/Listeners on"
        );
    }
}

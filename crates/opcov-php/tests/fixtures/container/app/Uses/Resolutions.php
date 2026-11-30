<?php

namespace App\Uses;

use App\Facades\Billing;
use App\Services\Clock;
use App\Services\Exporter;
use App\Services\Mailer;
use App\Services\Notifier;
use App\Services\PaymentGateway;
use App\Services\Queue;
use App\Services\Shipping;
use App\Services\Store;
use Illuminate\Contracts\Container\Container;
use Illuminate\Foundation\Application;
use Illuminate\Support\Facades\App;

class Resolutions
{
    public function __construct(private Application $app)
    {
    }

    public function keys(Container $container): void
    {
        app('reports')->run();
        resolve('reports')->run();
        $this->app->make('reports')->run();
        App::make('reports')->run();
        $this->app['reports']->run();
        app()->makeWith('reports', [])->run();
        $container->get('reports')->run();
        app('reporting')->run();
        app('chain')->run();
        app('nothing')->run();
    }

    public function classes(): void
    {
        app(PaymentGateway::class)->refund();
        app(Shipping::class)->track();
        app(Notifier::class)->deliver();
        app(Clock::class)->tick();
        app(Exporter::class)->export();
        app(Store::class)->put();
        app(Queue::class)->push();
        app('exports')->export();
        app(Mailer::class)->send();
    }

    public function decorated(): void
    {
        app('ledger')->cachedOnly();
        app('journal')->journalOnly();
        app('maybe')->maybeOnly();
        app('post')->publish();
    }

    public function framework(): void
    {
        app('cache')->store();
        app('db')->connection();
        foreach ($this->app->tagged('reports') as $report) {
            $report->render();
        }
    }

    public function facades(): void
    {
        Billing::invoice();
        \Facades\App\Services\Reports::run();
    }

    public function more(Container $container): void
    {
        $container->get(PaymentGateway::class)->refund();
        $this->app->reports->run();
        app('untyped')->run();
        \App\Facades\Notifications::deliver();
    }
}

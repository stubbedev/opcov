<?php

namespace App\Providers;

use App\Http\ArchiveController;
use App\Http\AudioController;
use App\Http\AvatarUploader;
use App\Http\ExportController;
use App\Http\ImportController;
use App\Http\PhotoController;
use App\Http\ReportMailer;
use App\Services\AcmeTenant;
use App\Services\BillingService;
use App\Services\CachedLedger;
use App\Services\Clock;
use App\Services\DailyReport;
use App\Services\Dhl;
use App\Services\Filesystem;
use App\Services\Journal;
use App\Services\Ledger;
use App\Services\Mailer;
use App\Services\MailNotifier;
use App\Services\Maybe;
use App\Services\Notifier;
use App\Services\PaymentGateway;
use App\Services\Post;
use App\Services\Reports;
use App\Services\S3Filesystem;
use App\Services\Shipping;
use App\Services\SmsNotifier;
use App\Services\SmtpMailer;
use App\Services\StripeGateway;
use App\Services\SystemClock;
use App\Services\Ups;
use App\Services\WeeklyReport;
use Illuminate\Foundation\Application;
use Illuminate\Support\Facades\App;
use Illuminate\Support\Facades\Route;
use Illuminate\Support\ServiceProvider;

class ContainerServiceProvider extends ServiceProvider
{
    public $bindings = [
        Notifier::class => SmsNotifier::class,
    ];

    public $singletons = [
        Clock::class => SystemClock::class,
        'billing' => BillingService::class,
    ];

    public function register(): void
    {
        $this->app->singleton('reports', fn () => new Reports());
        $this->app->bind(PaymentGateway::class, StripeGateway::class);
        $this->app->bind(fn (): Mailer => new SmtpMailer());
        if (random_int(0, 1) === 1) {
            $this->app->bind(Shipping::class, Dhl::class);
        } else {
            $this->app->bind(Shipping::class, Ups::class);
        }
        $this->app->alias('reports', 'reporting');
        $this->app->singleton('ledger', function () {
            return new Ledger();
        });
        $this->app->extend('ledger', fn (Ledger $ledger) => new CachedLedger($ledger));
        $this->app->singleton('journal', fn () => new Journal());
        $this->app->extend('journal', function ($journal) {
            return $journal;
        });
        $this->app->bindIf('maybe', fn () => new Maybe());
        $this->app->tag([DailyReport::class, WeeklyReport::class], 'reports');
        $this->app->when(PhotoController::class)->needs(Filesystem::class)->give(S3Filesystem::class);
        App::when(AudioController::class)->needs(Filesystem::class)->give(S3Filesystem::class);
        $this->app->when(ReportMailer::class)->needs('$reports')->giveTagged('reports');
        $this->app->singleton('tenant', fn (): AcmeTenant => new AcmeTenant());
        App::singleton('chain', fn (Application $app) => $app->make('reports'));
        Route::bind('post', fn (string $value) => new Post());
        $this->more();
    }

    private function more(): void
    {
        $this->app->singleton('untyped', function ($app) {
            return $app->make('reports');
        });
        $this->app->singleton('wrapped', fn () => new Journal());
        $this->app->extend('wrapped', function ($journal, $app) {
            $journal->journalOnly();

            return $journal;
        });
        $this->app->resolving(Reports::class, function ($reports, $app) {
            $reports->run();
        });
        $when = $this->app->when(ArchiveController::class);
        $when->needs(Filesystem::class)->give(S3Filesystem::class);
        $this->app->when([ExportController::class, ImportController::class])
            ->needs(Filesystem::class)
            ->give(S3Filesystem::class);
        $this->app->when(AvatarUploader::class)->needs(Filesystem::class)->give(S3Filesystem::class);
        if (random_int(0, 1) === 1) {
            $this->app->singleton('notify', SmsNotifier::class);
        } else {
            $this->app->singleton('notify', MailNotifier::class);
        }
    }
}

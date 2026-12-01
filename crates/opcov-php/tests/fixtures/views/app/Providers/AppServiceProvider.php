<?php

namespace App\Providers;

use App\View\Components\Alert;
use App\View\Composers\CartComposer;
use App\View\Composers\NavigationComposer;
use App\View\Composers\ProfileComposer;
use Illuminate\Support\Facades\Blade;
use Illuminate\Support\Facades\View;
use Illuminate\Support\ServiceProvider;

class AppServiceProvider extends ServiceProvider
{
    public function boot(): void
    {
        Blade::component('notice', Alert::class);
        Blade::directive('money', fn ($amount) => "<?php echo \\App\\Support\\Money::format($amount); ?>");
        Blade::if('admin', fn () => true);
        Blade::directive('not-a-name', fn () => '');
        View::composer('profile', ProfileComposer::class);
        View::composer('layouts.*', NavigationComposer::class);
        View::composer(config('shop.views'), CartComposer::class);
        $this->loadViewsFrom(__DIR__ . '/../../modules/shop/views', 'shop');
    }
}

<?php

namespace App\Providers;

use App\View\Components\Alert;
use App\View\Composers\CartComposer;
use App\View\Composers\NavigationComposer;
use App\View\Composers\ProfileComposer;
use Illuminate\Support\Facades\Blade;
use Illuminate\Support\Facades\View;
use Illuminate\Support\ServiceProvider;
use Illuminate\View\Compilers\BladeCompiler;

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
        $this->callAfterResolving(BladeCompiler::class, function (BladeCompiler $blade) {
            $blade->directive('stamp', fn ($value) => "<?php echo \\App\\Support\\Money::stamp($value); ?>");
            $blade->anonymousComponentPath(base_path('kit/components'), 'kit');
        });
        $this->app->afterResolving('blade.compiler', function ($compiler) {
            $compiler->component('banner', Alert::class);
        });
        $this->callAfterResolving('view', function ($view) {
            $view->addNamespace('archive', base_path('archive/views'));
        });
        $this->loadViewsFrom(__DIR__ . '/../../modules/shop/views', 'shop');
    }
}

<?php

namespace App\View\Composers;

use Illuminate\View\View;

class NavigationComposer
{
    public function compose(View $view): void
    {
        $view->with('links', []);
    }
}

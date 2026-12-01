<?php

namespace App\Providers;

use App\Validation\DependentRule;
use App\Validation\FlagRule;
use App\Validation\NameRule;
use Illuminate\Support\Facades\Validator;

class ValidationProvider
{
    public function boot(): void
    {
        Validator::extend('uppercase_name', 'App\Validation\NameRule@check');
        Validator::extendImplicit('presentFlag', [FlagRule::class, 'present']);
        Validator::replacer('uppercase_name', NameRule::class);
        app('validator')->extendDependent('dependent_rule', DependentRule::class);
    }
}

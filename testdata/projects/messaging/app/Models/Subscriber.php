<?php

namespace App\Models;

use Illuminate\Contracts\Translation\HasLocalePreference;

class Subscriber implements HasLocalePreference
{
    public function preferredLocale()
    {
        return 'en';
    }
}

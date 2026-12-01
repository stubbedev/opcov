<?php

namespace App\Models;

use Illuminate\Contracts\Translation\HasLocalePreference;

class Customer implements HasLocalePreference
{
    public function preferredLocale()
    {
        return 'da';
    }
}

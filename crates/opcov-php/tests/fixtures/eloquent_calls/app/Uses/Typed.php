<?php

namespace App\Uses;

use App\Models\Profile;

class Typed
{
    public function read(Profile $profile): void
    {
        $profile->tones->first()->label();
        $profile->labels->first()->label();
        $profile->notes->toArray();
        $profile->badge->shine();
        $profile->plain->shine();
        echo $profile->amount;
    }
}

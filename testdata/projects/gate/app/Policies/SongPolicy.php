<?php

namespace App\Policies;

class SongPolicy
{
    public function update($user, $song)
    {
        return true;
    }

    public function export($user, $song)
    {
        return true;
    }
}

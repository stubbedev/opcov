<?php

namespace App\Policies;

class VideoRules
{
    public function update($user, $video)
    {
        return true;
    }
}

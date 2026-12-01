<?php

namespace App\Policies;

class TagRules
{
    public function update($user, $tag)
    {
        return true;
    }
}

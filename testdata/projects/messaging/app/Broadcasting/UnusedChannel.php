<?php

namespace App\Broadcasting;

class UnusedChannel
{
    public function join($user)
    {
        return true;
    }
}

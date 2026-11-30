<?php

namespace App\Models;

class Story extends Post
{
    protected $casts = [
        'published_at' => 'immutable_datetime',
    ];
}

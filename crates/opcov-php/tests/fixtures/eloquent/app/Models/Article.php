<?php

namespace App\Models;

class Article extends Post
{
    protected $casts = [
        'published_at' => 'immutable_datetime',
    ];
}

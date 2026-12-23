<?php

namespace App\Http\Resources;

use Illuminate\Http\Resources\Json\ResourceCollection;

class TagList extends ResourceCollection
{
    public $collects = TagResource::class;
}

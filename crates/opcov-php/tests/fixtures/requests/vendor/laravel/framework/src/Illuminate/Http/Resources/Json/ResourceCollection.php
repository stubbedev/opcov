<?php

namespace Illuminate\Http\Resources\Json;

class ResourceCollection extends JsonResource
{
    public $collects;

    public function toArray($request)
    {
        return [];
    }
}

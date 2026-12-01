<?php

namespace Illuminate\Support\Traits;

use Illuminate\Http\Resources\Json\ResourceCollection;

trait TransformsToResourceCollection
{
    public function toResourceCollection(?string $resourceClass = null): ResourceCollection
    {
        return $resourceClass::collection($this);
    }
}

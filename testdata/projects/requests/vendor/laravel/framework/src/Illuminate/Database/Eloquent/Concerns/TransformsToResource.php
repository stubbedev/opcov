<?php

namespace Illuminate\Database\Eloquent\Concerns;

use Illuminate\Http\Resources\Json\JsonResource;

trait TransformsToResource
{
    public function toResource(?string $resourceClass = null): JsonResource
    {
        return $resourceClass::make($this);
    }
}

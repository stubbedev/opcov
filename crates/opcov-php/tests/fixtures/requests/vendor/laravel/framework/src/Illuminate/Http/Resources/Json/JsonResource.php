<?php

namespace Illuminate\Http\Resources\Json;

use Illuminate\Contracts\Support\Responsable;
use JsonSerializable;

class JsonResource implements JsonSerializable, Responsable
{
    public $resource;

    public function __construct($resource)
    {
        $this->resource = $resource;
    }

    public static function make(...$parameters)
    {
        return new static(...$parameters);
    }

    /**
     * @return \Illuminate\Http\Resources\Json\AnonymousResourceCollection
     */
    public static function collection($resource)
    {
        return new AnonymousResourceCollection($resource, static::class);
    }

    public function resolve($request = null)
    {
        return $this->toArray($request);
    }

    public function toArray($request)
    {
        return [];
    }

    public function with($request)
    {
        return [];
    }

    public function toResponse($request)
    {
        return null;
    }

    public function jsonSerialize(): array
    {
        return $this->resolve();
    }
}

<?php

namespace Spatie\LaravelData\Concerns;

use Illuminate\Http\Request;

trait ResponsableData
{
    public function toResponse($request)
    {
        return $this->transform();
    }

    protected function calculateResponseStatus(Request $request): int
    {
        return 200;
    }

    public static function allowedRequestIncludes(): ?array
    {
        return [];
    }

    public static function allowedRequestExcludes(): ?array
    {
        return [];
    }

    public static function allowedRequestOnly(): ?array
    {
        return [];
    }

    public static function allowedRequestExcept(): ?array
    {
        return [];
    }
}

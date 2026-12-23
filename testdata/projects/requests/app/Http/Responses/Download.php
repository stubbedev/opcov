<?php

namespace App\Http\Responses;

use Illuminate\Contracts\Support\Responsable;

class Download implements Responsable
{
    public function toResponse($request)
    {
        return null;
    }
}

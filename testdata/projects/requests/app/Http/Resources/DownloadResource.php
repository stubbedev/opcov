<?php

namespace App\Http\Resources;

use Illuminate\Http\Resources\Json\JsonResource;

class DownloadResource extends JsonResource
{
    public static function collection($resource)
    {
        return parent::collection($resource);
    }

    public function toArray($request)
    {
        return [];
    }
}

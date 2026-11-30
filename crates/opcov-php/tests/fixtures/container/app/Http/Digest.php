<?php

namespace App\Http;

use Illuminate\Container\Attributes\Tag;

class Digest
{
    public function __construct(#[Tag('reports')] iterable $reports)
    {
        foreach ($reports as $report) {
            $report->render();
        }
    }
}

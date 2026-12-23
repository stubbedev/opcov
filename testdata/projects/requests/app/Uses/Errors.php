<?php

namespace App\Uses;

use App\Exceptions\Failed;
use App\Http\Responses\Download;

class Errors
{
    public function run($unknown, bool $flag): void
    {
        throw new Failed();
    }

    public function conditionally(bool $flag): void
    {
        throw_if($flag, Failed::class);
        report(new Failed());
        abort(404);
        abort(new Download());
    }

    public function rethrow($unknown): void
    {
        throw $unknown;
    }

    public function other(): void
    {
        throw new \RuntimeException();
    }
}

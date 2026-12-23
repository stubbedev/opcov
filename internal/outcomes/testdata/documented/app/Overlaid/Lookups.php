<?php

namespace App\Overlaid;

use Illuminate\Database\Lookup;

final class Lookups
{
    public function found(): string
    {
        return Lookup::find('a') ?? 'nothing';
    }

    public function nested(): ?string
    {
        return Lookup::nested('a')?->named('b');
    }

    public function named(): string
    {
        return Lookup::named('a') ?? 'nothing';
    }

    public function halted(): void
    {
        Lookup::halt(Lookup::find('a'));
    }
}

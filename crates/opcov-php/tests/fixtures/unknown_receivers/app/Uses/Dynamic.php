<?php

namespace App\Uses;

use App\Receipts\Label;
use App\Receipts\PartyAgreement;

final class Dynamic
{
    public function meta(string $meta): object
    {
        $class = 'App\\Meta\\' . $meta;
        return new $class($this);
    }

    public function batch(string $jobClass, array $ids): object
    {
        return new $jobClass(1, $ids, 'a', 'b');
    }

    public function receipt(string $mailClass, PartyAgreement $agreement, string $baseUrl): object
    {
        return new $mailClass($agreement, $baseUrl, []);
    }

    public function labelled(string $class, Label $label): object
    {
        return new $class($label, 'realm', []);
    }

    public function spread(string $class, array $arguments): object
    {
        return new $class(...$arguments);
    }
}
